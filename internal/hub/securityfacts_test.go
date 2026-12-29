package hub

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// The security facts reach the inventory answer (#1115). An agent that sends
// none (an older one, or a machine without apt) is "not reported", and a fact
// it could not tell is left out, never false.
func TestSecurityFactsOfAnAgent(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	beat := func(sess *session, f *agentv1.SecurityFacts) {
		t.Helper()
		if err := h.agents.handle(sess, &agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Heartbeat{Heartbeat: &agentv1.Heartbeat{SecurityFacts: f}}}); err != nil {
			t.Fatal(err)
		}
	}
	body := func() *SecurityFactsBody {
		t.Helper()
		b, _, err := h.inventoryBody(t.Context(), "a", &inventoryRecord{collectedAt: time.Now(), receivedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		return b.SecurityFacts
	}
	sess := h.agents.register("a", &agentv1.Hello{}, 1, "", false)
	beat(sess, nil)
	if got := body(); got != nil {
		t.Fatalf("an older agent: %+v, want not reported", got)
	}
	beat(sess, &agentv1.SecurityFacts{UnattendedUpgrades: proto.Bool(true)})
	beat(sess, nil) // unchanged facts are not repeated
	if got := body(); got == nil || got.UnattendedUpgrades == nil || !*got.UnattendedUpgrades {
		t.Fatalf("got %+v, want true", got)
	}
	beat(sess, &agentv1.SecurityFacts{})
	if got := body(); got == nil || got.UnattendedUpgrades != nil {
		t.Fatalf("got %+v, want the fact left out", got)
	}
	// A new connection starts from nothing.
	h.agents.register("a", &agentv1.Hello{}, 1, "", false)
	if got := body(); got != nil {
		t.Fatalf("after a reconnect: %+v", got)
	}
}
