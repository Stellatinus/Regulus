package hub

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/CodexCircle/Regulus/internal/agent"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/protocol"
)

func startTestAgentServer(t *testing.T, srv *agentServer) (*grpc.ClientConn, func()) {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	gs := grpc.NewServer()
	agentv1.RegisterAgentServiceServer(gs, srv)
	go func() { _ = gs.Serve(lis) }()
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	return conn, func() {
		_ = conn.Close()
		gs.Stop()
		_ = lis.Close()
	}
}

func TestWelcomeClusterStateForCapableAndOlderAgents(t *testing.T) {
	srv := newAgentServer(slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.clusterState = func(agentID string) (string, bool, uint64, []*agentv1.HubEndpoint) {
		return "hub-redundant", true, 7, []*agentv1.HubEndpoint{
			{HubId: "hub-1", Address: "10.0.0.1:8443"},
			{HubId: "hub-2", Address: "10.0.0.2:8443"},
		}
	}
	conn, cleanup := startTestAgentServer(t, srv)
	defer cleanup()
	client := agentv1.NewAgentServiceClient(conn)

	// 1. Older agent (SupportsClusterState == false): gets none of the new
	// Welcome fields, and the hub records NodeRole == "" ("not reported").
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	oldStream, err := client.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := oldStream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Hello{Hello: &agentv1.Hello{
		ProtocolVersion:    protocol.Version,
		MinProtocolVersion: protocol.MinSupported,
		AgentId:            "agent-old",
	}}}); err != nil {
		t.Fatal(err)
	}
	first, err := oldStream.Recv()
	if err != nil {
		t.Fatal(err)
	}
	wOld := first.GetWelcome()
	if wOld == nil {
		t.Fatalf("expected Welcome, got %v", first)
	}
	if wOld.GetRole() != "" || wOld.GetPureHub() || wOld.GetTerm() != 0 || len(wOld.GetHubs()) != 0 {
		t.Fatalf("older agent got cluster state in Welcome: %+v", wOld)
	}
	var oldInfo AgentInfo
	for _, a := range srv.agents() {
		if a.ID == "agent-old" {
			oldInfo = a
		}
	}
	if oldInfo.SupportsClusterState || oldInfo.NodeRole != "" {
		t.Fatalf("older agent info = %+v, want SupportsClusterState=false and empty NodeRole", oldInfo)
	}
	// Sending UpdateClusterState to an older agent must be refused.
	_, err = srv.sendCommand(ctx, "agent-old", &agentv1.Command{
		Kind: &agentv1.Command_UpdateClusterState{
			UpdateClusterState: &agentv1.UpdateClusterState{Role: "agent", Term: 7},
		},
	})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("sendCommand(UpdateClusterState) to older agent err = %v, want FailedPrecondition", err)
	}
	_ = oldStream.CloseSend()

	// 2. Capable agent (SupportsClusterState == true): receives role, pure_hub,
	// term and ordered hub list in Welcome.
	newStream, err := client.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := newStream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Hello{Hello: &agentv1.Hello{
		ProtocolVersion:      protocol.Version,
		MinProtocolVersion:   protocol.MinSupported,
		AgentId:              "agent-new",
		SupportsClusterState: true,
	}}}); err != nil {
		t.Fatal(err)
	}
	firstNew, err := newStream.Recv()
	if err != nil {
		t.Fatal(err)
	}
	wNew := firstNew.GetWelcome()
	if wNew == nil {
		t.Fatalf("expected Welcome, got %v", firstNew)
	}
	if wNew.GetRole() != "hub-redundant" || !wNew.GetPureHub() || wNew.GetTerm() != 7 || len(wNew.GetHubs()) != 2 {
		t.Fatalf("capable agent Welcome = %+v", wNew)
	}
	if wNew.GetHubs()[0].GetHubId() != "hub-1" || wNew.GetHubs()[1].GetAddress() != "10.0.0.2:8443" {
		t.Fatalf("capable agent Hubs = %+v", wNew.GetHubs())
	}
	var newInfo AgentInfo
	for _, a := range srv.agents() {
		if a.ID == "agent-new" {
			newInfo = a
		}
	}
	if !newInfo.SupportsClusterState || newInfo.NodeRole != "hub-redundant" {
		t.Fatalf("capable agent info = %+v", newInfo)
	}
	_ = newStream.CloseSend()
}

func TestAgentPersistsWelcomeAndUpdateClusterStateCommand(t *testing.T) {
	srv := newAgentServer(slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.clusterState = func(agentID string) (string, bool, uint64, []*agentv1.HubEndpoint) {
		return "agent", false, 3, []*agentv1.HubEndpoint{
			{HubId: "hub-1", Address: "10.0.0.1:8443"},
		}
	}
	conn, cleanup := startTestAgentServer(t, srv)
	defer cleanup()

	stateDir := t.TempDir()
	connected := make(chan struct{}, 1)
	opts := agent.Options{
		ID:       "agent-persisted",
		StateDir: stateDir,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Connected: func() {
			select {
			case connected <- struct{}{}:
			default:
			}
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- agent.Run(ctx, conn, opts)
	}()

	select {
	case <-connected:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for agent to connect")
	}

	// Verify Welcome persisted into noderole.Store.
	store := noderole.NewStore(stateDir)
	st, ok, err := store.Load()
	if err != nil || !ok {
		t.Fatalf("store.Load() = %+v, %v, %v", st, ok, err)
	}
	if st.Role != noderole.RoleAgent || st.PureHub || st.Term != 3 || len(st.Hubs) != 1 || st.Hubs[0].ID != "hub-1" {
		t.Fatalf("persisted Welcome state = %+v", st)
	}

	// Push an UpdateClusterState command while connected.
	res, err := srv.sendCommand(ctx, "agent-persisted", &agentv1.Command{
		Kind: &agentv1.Command_UpdateClusterState{
			UpdateClusterState: &agentv1.UpdateClusterState{
				Role:    "hub-redundant",
				PureHub: true,
				Term:    4,
				Hubs: []*agentv1.HubEndpoint{
					{HubId: "hub-1", Address: "10.0.0.1:8443"},
					{HubId: "hub-2", Address: "10.0.0.2:8443"},
				},
			},
		},
	})
	if err != nil || !res.GetSuccess() {
		t.Fatalf("UpdateClusterState result = %+v, err = %v", res, err)
	}
	st, _, err = store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if st.Role != noderole.RoleHubRedundant || !st.PureHub || st.Term != 4 || len(st.Hubs) != 2 {
		t.Fatalf("updated state = %+v", st)
	}

	// Stale term in UpdateClusterState must be refused by the agent.
	res, err = srv.sendCommand(ctx, "agent-persisted", &agentv1.Command{
		Kind: &agentv1.Command_UpdateClusterState{
			UpdateClusterState: &agentv1.UpdateClusterState{
				Role: "agent",
				Term: 2,
			},
		},
	})
	if err != nil || res.GetSuccess() {
		t.Fatalf("stale term UpdateClusterState = %+v, err = %v; want Success=false", res, err)
	}

	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Errorf("agent.Run: %v", err)
	}
}
