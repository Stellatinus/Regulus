package hub

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/protocol"
	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func TestClusterRegistryWelcomeAndPushUpdate(t *testing.T) {
	t.Parallel()
	db := storagetest.Open(t, filepath.Join(t.TempDir(), "hub.db"))
	reg := newClusterRegistry(&storage.HubDB{Read: db, Write: db})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Populate the hub database registry with a non-default term, ordered hubs,
	// and a node role.
	if err := reg.setClusterState(ctx, 5, []noderole.HubEndpoint{
		{ID: "hub-a", Address: "hub-a.example:8444"},
		{ID: "hub-b", Address: "hub-b.example:8444"},
	}); err != nil {
		t.Fatalf("setClusterState: %v", err)
	}
	if err := reg.setNodeRole(ctx, "node-1", noderole.RoleHubRedundant, true); err != nil {
		t.Fatalf("setNodeRole: %v", err)
	}

	srv := newAgentServer(slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.clusterState = func(agentID string) (string, bool, uint64, []*agentv1.HubEndpoint) {
		return reg.stateFor(context.Background(), agentID)
	}
	conn, cleanup := startTestAgentServer(t, srv)
	defer cleanup()
	client := agentv1.NewAgentServiceClient(conn)

	// Connect an agent that supports cluster state.
	streamNew, err := client.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := streamNew.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Hello{Hello: &agentv1.Hello{
		AgentId:              "node-1",
		ProtocolVersion:      protocol.Version,
		MinProtocolVersion:   protocol.MinSupported,
		SupportsClusterState: true,
	}}}); err != nil {
		t.Fatal(err)
	}
	firstNew, err := streamNew.Recv()
	if err != nil {
		t.Fatal(err)
	}
	wNew := firstNew.GetWelcome()
	if wNew == nil {
		t.Fatalf("expected Welcome, got %v", firstNew)
	}
	if wNew.GetRole() != "hub-redundant" || !wNew.GetPureHub() || wNew.GetTerm() != 5 || len(wNew.GetHubs()) != 2 {
		t.Fatalf("Welcome from registry = %+v, want hub-redundant pure_hub=true term=5 2 hubs", wNew)
	}
	if wNew.GetHubs()[0].GetHubId() != "hub-a" || wNew.GetHubs()[1].GetHubId() != "hub-b" {
		t.Fatalf("Welcome hubs order = %+v", wNew.GetHubs())
	}

	// Connect an older agent (SupportsClusterState == false).
	streamOld, err := client.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := streamOld.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Hello{Hello: &agentv1.Hello{
		AgentId:            "node-old",
		ProtocolVersion:    protocol.Version,
		MinProtocolVersion: protocol.MinSupported,
	}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := streamOld.Recv(); err != nil {
		t.Fatal(err)
	}

	// Respond to UpdateClusterState on streamNew.
	pushed := make(chan *agentv1.UpdateClusterState, 2)
	go func() {
		for {
			msg, err := streamNew.Recv()
			if err != nil {
				return
			}
			if cmd := msg.GetCommand(); cmd != nil {
				if u := cmd.GetUpdateClusterState(); u != nil {
					pushed <- u
					_ = streamNew.Send(&agentv1.AgentMessage{
						Payload: &agentv1.AgentMessage_CommandResult{
							CommandResult: &agentv1.CommandResult{
								CommandId: cmd.GetId(),
								Success:   true,
							},
						},
					})
				}
			}
		}
	}()

	// Update the term and push to connected capable agents.
	if err := reg.setClusterState(ctx, 6, []noderole.HubEndpoint{
		{ID: "hub-b", Address: "hub-b.example:8444"},
	}); err != nil {
		t.Fatalf("setClusterState(6): %v", err)
	}
	srv.pushClusterState(ctx)

	select {
	case u := <-pushed:
		if u.GetRole() != "hub-redundant" || !u.GetPureHub() || u.GetTerm() != 6 || len(u.GetHubs()) != 1 || u.GetHubs()[0].GetHubId() != "hub-b" {
			t.Fatalf("pushed UpdateClusterState = %+v", u)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for UpdateClusterState push")
	}

	// Stale term must be refused (NODE-2).
	if err := reg.setClusterState(ctx, 4, nil); err == nil {
		t.Fatal("expected error when setting stale term 4 < 6")
	}
}

// The registry is filled from the node state at startup and on a failover, so
// an installation that had a term or a pure hub before it keeps them (UPD-1),
// and the term never goes down (NODE-2).
func TestClusterRegistrySeededFromNodeState(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db := storagetest.Open(t, filepath.Join(dir, "hub.db"))
	h := &Hub{cluster: newClusterRegistry(&storage.HubDB{Read: db, Write: db})}
	h.cfg.DataDir = dir
	ctx := context.Background()
	save := func(st noderole.State) {
		t.Helper()
		if err := noderole.NewStore(dir).Save(st); err != nil {
			t.Fatal(err)
		}
	}
	check := func(step string, wantPure bool, wantTerm uint64, wantHubs int) {
		t.Helper()
		role, pure, term, hubs := h.cluster.stateFor(ctx, BuiltinAgentID)
		if role != "hub" || pure != wantPure || term != wantTerm || len(hubs) != wantHubs {
			t.Fatalf("%s: role=%q pure=%t term=%d hubs=%d, want hub %t %d %d", step, role, pure, term, len(hubs), wantPure, wantTerm, wantHubs)
		}
	}

	h.seedClusterRegistry(ctx)
	check("no node state", false, 1, 0)

	save(noderole.State{Role: noderole.RoleHub, PureHub: true, Term: 7, Hubs: []noderole.HubEndpoint{{ID: "hub-a", Address: "a.example:8444"}}})
	h.seedClusterRegistry(ctx)
	check("pure hub", true, 7, 1)

	save(noderole.State{Role: noderole.RoleHub, PureHub: true, Term: 3})
	h.seedClusterRegistry(ctx)
	check("lower term", true, 7, 1)

	save(noderole.State{Role: noderole.RoleHubRedundant, Term: 9})
	h.seedClusterRegistry(ctx)
	check("redundant hub writes nothing", true, 7, 1)

	save(noderole.State{Role: noderole.RoleHubRedundant, Term: 7, SelfHubID: "hub-b"})
	if err := h.commitFailover(FailoverState{}, FailoverState{Term: 8, ActiveHubID: "hub-b"}); err != nil {
		t.Fatalf("commitFailover: %v", err)
	}
	check("failover", false, 8, 1)
}

func TestClusterRegistryNodeType(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := storagetest.Open(t, filepath.Join(t.TempDir(), "hub.db"))
	reg := newClusterRegistry(&storage.HubDB{Read: db, Write: db})

	if err := reg.setNodeRole(ctx, BuiltinAgentID, noderole.RoleHub, false); err != nil {
		t.Fatal(err)
	}
	if err := reg.setNodeRole(ctx, "backup-1", noderole.RoleHubRedundant, true); err != nil {
		t.Fatal(err)
	}
	if err := reg.setNodeType(ctx, "node-1", "compute"); err != nil {
		t.Fatal(err)
	}
	if err := reg.setNodeType(ctx, BuiltinAgentID, "compute"); !errors.Is(err, errNodeTypeFixed) {
		t.Fatalf("setNodeType(local) = %v, want errNodeTypeFixed", err)
	}
	if err := reg.setNodeType(ctx, "backup-1", "compute"); !errors.Is(err, errNodeTypeFixed) {
		t.Fatalf("setNodeType(backup-1) = %v, want errNodeTypeFixed", err)
	}
	if err := reg.setNodeType(ctx, "node-1", "bogus"); err == nil {
		t.Fatal("setNodeType(bogus) succeeded, want error")
	}

	types, err := reg.nodeTypes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if types[BuiltinAgentID] != "hub" || types["backup-1"] != "hub-backup" || types["node-1"] != "compute" {
		t.Fatalf("unexpected nodeTypes map: %+v", types)
	}
}
