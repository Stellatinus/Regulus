package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/inventory"
)

// invHub records what the agent sends and lets a test send commands.
type invHub struct {
	inv  chan *agentv1.InventorySnapshot
	res  chan *agentv1.CommandResult
	cmds chan *agentv1.Command
}

func newInvHub(t *testing.T) (*invHub, *grpc.ClientConn) {
	h := &invHub{inv: make(chan *agentv1.InventorySnapshot, 16), res: make(chan *agentv1.CommandResult, 16), cmds: make(chan *agentv1.Command, 4)}
	conn := newFakeHub(t, func(_ int, stream grpc.BidiStreamingServer[agentv1.AgentMessage, agentv1.HubMessage]) error {
		if _, err := stream.Recv(); err != nil {
			return err
		}
		if err := stream.Send(welcome("a", time.Hour, time.Hour)); err != nil {
			return err
		}
		go func() {
			for {
				select {
				case c := <-h.cmds:
					_ = stream.Send(&agentv1.HubMessage{Payload: &agentv1.HubMessage_Command{Command: c}})
				case <-stream.Context().Done():
					return
				}
			}
		}()
		for {
			msg, err := stream.Recv()
			if err != nil {
				return err
			}
			if s := msg.GetInventory(); s != nil {
				h.inv <- s
			}
			if r := msg.GetCommandResult(); r != nil {
				h.res <- r
			}
		}
	})
	return h, conn
}

func fakeInventory(t *testing.T) (*inventory.Collector, string) {
	root := t.TempDir()
	for p, c := range map[string]string{
		"/etc/passwd":                     "root:x:0:0::/root:/bin/sh\n",
		"/proc/sys/kernel/hostname":       "node\n",
		"/proc/sys/kernel/random/boot_id": "b1\n",
	} {
		full := filepath.Join(root, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &inventory.Collector{Root: root, Now: time.Now}, root
}

func TestInventoryHeaderRefreshAndChange(t *testing.T) {
	hub, conn := newInvHub(t)
	col, root := fakeInventory(t)
	o := opts()
	o.Inventory = InventoryOptions{Enabled: true, Collector: col, CheckEvery: 50 * time.Millisecond}
	runAgent(t, conn, o)

	next := func() *agentv1.InventorySnapshot {
		t.Helper()
		select {
		case s := <-hub.inv:
			return s
		case <-time.After(5 * time.Second):
			t.Fatal("no inventory")
		}
		return nil
	}
	h := next()
	if !h.GetHeaderOnly() || h.GetFingerprint() == "" || h.GetInventoryVersion() != inventory.Version || h.GetNetwork() != nil {
		t.Fatalf("header: %v", h)
	}
	// Nothing changes: no snapshot comes by itself.
	select {
	case s := <-hub.inv:
		t.Fatalf("unexpected snapshot %v", s)
	case <-time.After(200 * time.Millisecond):
	}
	// The hub asks: a full snapshot, then the answer.
	hub.cmds <- &agentv1.Command{Id: "c1", Kind: &agentv1.Command_InventoryRefresh{InventoryRefresh: &agentv1.InventoryRefresh{}}}
	full := next()
	if full.GetHeaderOnly() || full.GetTrigger() != inventory.TriggerRequest || full.GetNetwork().GetHostname() != "node" {
		t.Fatalf("full: %v", full)
	}
	select {
	case r := <-hub.res:
		if r.GetCommandId() != "c1" || !r.GetSuccess() {
			t.Fatalf("result: %v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no result")
	}
	// A new account: the next check sends a snapshot on its own.
	if err := os.WriteFile(filepath.Join(root, "/etc/passwd"), []byte("root:x:0:0::/root:/bin/sh\nbob:x:1000:1000::/home/bob:/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ch := next()
	if ch.GetTrigger() != inventory.TriggerChange || len(ch.GetUsers().GetUsers()) != 2 {
		t.Fatalf("change: %v", ch)
	}
}

func TestInventoryOffByDefault(t *testing.T) {
	hub, conn := newInvHub(t)
	runAgent(t, conn, opts())
	hub.cmds <- &agentv1.Command{Id: "c1", Kind: &agentv1.Command_InventoryRefresh{InventoryRefresh: &agentv1.InventoryRefresh{}}}
	select {
	case r := <-hub.res:
		if r.GetSuccess() || r.GetError() != "unsupported command" {
			t.Fatalf("result: %v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no result")
	}
	select {
	case s := <-hub.inv:
		t.Fatalf("an agent without the inventory sent %v", s)
	default:
	}
}
