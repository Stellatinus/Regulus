package hub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

func unitsHeartbeat(items ...*agentv1.UnitItem) *agentv1.AgentMessage {
	return &agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Heartbeat{Heartbeat: &agentv1.Heartbeat{
		SentAt: timestamppb.Now(),
		Units:  &agentv1.UnitsState{Managed: true, Items: items},
	}}}
}

var (
	okItem      = &agentv1.UnitItem{Id: "unit:regulus-agent-update.path", Kind: "unit", Name: "regulus-agent-update.path", Status: "ok", Feature: "updates"}
	missingItem = &agentv1.UnitItem{Id: "unit:regulus-agent-apps.path", Kind: "unit", Name: "regulus-agent-apps.path", Status: "missing", Fixable: true, Feature: "apps"}
	noFixItem   = &agentv1.UnitItem{Id: "unit:regulus-agent-update.service", Kind: "unit", Name: "regulus-agent-update.service", Status: "differs", Feature: "updates"}
)

func unitsOf(h *Hub, id string) *UnitsReport {
	for _, a := range h.Agents() {
		if a.ID == id {
			return a.Units
		}
	}
	return nil
}

// startUnitsHub is a hub that does not drop the agents these tests play. They
// send a heartbeat or two and then only answer commands, and startHub's hub
// removes an agent after three silent intervals of 100 ms: less than a slow
// database write can take between a test's heartbeat and its command (#1311).
func startUnitsHub(t *testing.T) *Hub {
	t.Helper()
	return startHub(t, WithAgentIntervals(time.Hour, time.Hour))
}

// An agent that reports nothing (an older one) has no units report: the node
// API leaves the field out and the dashboard says "not reported", never "ok".
func TestAnAgentThatReportsNoUnitsHasNone(t *testing.T) {
	t.Parallel()
	h := startUnitsHub(t)
	stream, _ := register(t, h, "old")
	if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Heartbeat{Heartbeat: &agentv1.Heartbeat{SentAt: timestamppb.Now()}}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "heartbeat", func() bool { return !h.Agents()[0].LastHeartbeat.IsZero() })
	a := h.Agents()[0]
	if a.Units != nil {
		t.Fatalf("units = %+v from an agent that sent none", a.Units)
	}
	if j := toAgentJSON(a, time.Now(), time.Minute); j.Units != nil {
		t.Errorf("the node API shows %+v for an agent that reported nothing", j.Units)
	}
}

func TestTheNodeAPIListsOnlyTheUnitsThatAreNotOK(t *testing.T) {
	t.Parallel()
	h := startUnitsHub(t)
	stream, _ := register(t, h, "a")
	if err := stream.Send(unitsHeartbeat(okItem, missingItem, noFixItem)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "units", func() bool { return unitsOf(h, "a") != nil })
	j := toAgentJSON(h.Agents()[0], time.Now(), time.Minute).Units
	if j == nil || !j.Managed || j.Total != 3 || len(j.Problems) != 2 {
		t.Fatalf("units = %+v", j)
	}
	for _, p := range j.Problems {
		if !p.Problem() {
			t.Errorf("an ok unit is listed: %+v", p)
		}
	}
	// A later heartbeat without the field does not wipe what the agent said.
	if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Heartbeat{Heartbeat: &agentv1.Heartbeat{SentAt: timestamppb.Now()}}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if u := unitsOf(h, "a"); u == nil || len(u.Items) != 3 {
		t.Errorf("units after a heartbeat without them = %+v", u)
	}
	// All ok: nothing to list, and it is a report, not an absence.
	if err := stream.Send(unitsHeartbeat(okItem)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "all ok", func() bool { u := unitsOf(h, "a"); return u != nil && len(u.Items) == 1 })
	if j := toAgentJSON(h.Agents()[0], time.Now(), time.Minute).Units; j == nil || len(j.Problems) != 0 || j.Total != 1 {
		t.Errorf("units = %+v, want a report with no problem", j)
	}
}

// A peer cannot make the hub keep more than a few KiB.
func TestTheHubBoundsWhatAnAgentSaysAboutItsUnits(t *testing.T) {
	t.Parallel()
	h := startUnitsHub(t)
	stream, _ := register(t, h, "a")
	var items []*agentv1.UnitItem
	for i := range 100 {
		items = append(items, &agentv1.UnitItem{Id: fmt.Sprintf("unit:%d", i), Name: strings.Repeat("x", 2000), Status: "missing"})
	}
	if err := stream.Send(unitsHeartbeat(items...)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "units", func() bool { return unitsOf(h, "a") != nil })
	u := unitsOf(h, "a")
	if len(u.Items) != maxUnitItems || len(u.Items[0].Name) != maxUnitString {
		t.Errorf("%d items, first name %d bytes", len(u.Items), len(u.Items[0].Name))
	}
}

// answerRepair plays the agent: it receives the next command and answers it.
func answerRepair(t *testing.T, stream agentv1.AgentService_ConnectClient, ok bool, errText string) <-chan *agentv1.HostRepair {
	t.Helper()
	got := make(chan *agentv1.HostRepair, 1)
	go func() {
		for {
			msg, err := stream.Recv()
			if err != nil {
				return
			}
			cmd := msg.GetCommand()
			if cmd == nil {
				continue
			}
			res := &agentv1.CommandResult{CommandId: cmd.GetId(), Success: ok, Error: errText}
			if hr := cmd.GetHostRepair(); hr != nil {
				got <- hr
			} else {
				res.Success, res.Error = false, "unsupported command"
			}
			_ = stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_CommandResult{CommandResult: res}})
		}
	}()
	return got
}

func TestRepairUnitsSendsTheAgentTheIdsItReported(t *testing.T) {
	t.Parallel()
	h := startUnitsHub(t)
	stream, _ := register(t, h, "a")
	if err := stream.Send(unitsHeartbeat(okItem, missingItem, noFixItem)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "units", func() bool { return unitsOf(h, "a") != nil })
	got := answerRepair(t, stream, true, "")
	if err := h.RepairUnits(context.Background(), "admin", "a", []string{missingItem.Id}); err != nil {
		t.Fatal(err)
	}
	select {
	case hr := <-got:
		if len(hr.GetItems()) != 1 || hr.GetItems()[0] != missingItem.Id || hr.GetRequestedBy() != "admin" {
			t.Errorf("the agent got %v", hr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the agent got no command")
	}
}

func TestRepairUnitsRefusesBeforeSendingAnything(t *testing.T) {
	t.Parallel()
	h := startUnitsHub(t)
	stream, _ := register(t, h, "a")
	if err := stream.Send(unitsHeartbeat(okItem, missingItem, noFixItem)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "units", func() bool { return unitsOf(h, "a") != nil })
	got := answerRepair(t, stream, true, "")
	old, _ := register(t, h, "old")
	_ = old

	cases := []struct {
		name  string
		node  string
		items []string
		code  string
	}{
		{"an id the agent did not report", "a", []string{"unit:../../etc/cron.d/x"}, codeUnitsNotRepairable},
		{"an ok unit", "a", []string{okItem.Id}, codeUnitsNotRepairable},
		{"one the repair cannot create", "a", []string{noFixItem.Id}, codeUnitsNotRepairable},
		{"one bad id next to a good one", "a", []string{missingItem.Id, "dir:/etc"}, codeUnitsNotRepairable},
		{"nothing chosen", "a", nil, codeUnitsNoItems},
		{"an agent that reports no units", "old", []string{missingItem.Id}, codeUnitsNotReported},
		{"the hub's own server", BuiltinAgentID, []string{missingItem.Id}, codeUnitsHub},
	}
	for _, c := range cases {
		err := h.RepairUnits(context.Background(), "admin", c.node, c.items)
		var ref *UnitsRefusal
		if !errors.As(err, &ref) || ref.Code != c.code {
			t.Errorf("%s: %v, want code %s", c.name, err, c.code)
		}
	}
	if err := h.RepairUnits(context.Background(), "admin", "nobody", []string{missingItem.Id}); !errors.Is(err, ErrAgentNotFound) {
		t.Errorf("an unknown server: %v", err)
	}
	select {
	case hr := <-got:
		t.Errorf("a refused request reached the agent: %v", hr)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestRepairUnitsOfAnAgentThatDoesNotKnowTheCommandOrFails(t *testing.T) {
	t.Parallel()
	h := startUnitsHub(t)
	stream, _ := register(t, h, "a")
	if err := stream.Send(unitsHeartbeat(missingItem)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "units", func() bool { return unitsOf(h, "a") != nil })
	answerRepair(t, stream, false, "the helper is busy")
	err := h.RepairUnits(context.Background(), "admin", "a", []string{missingItem.Id})
	var ref *UnitsRefusal
	if !errors.As(err, &ref) || ref.Code != codeUnitsFailed || !strings.Contains(ref.Msg, "busy") {
		t.Errorf("a failure: %v", err)
	}
}

type fakeUnitsControl struct {
	err   error
	node  string
	items []string
}

func (f *fakeUnitsControl) RepairUnits(_ context.Context, _, node string, ids []string) error {
	f.node, f.items = node, ids
	return f.err
}

func TestUnitsRepairRoute(t *testing.T) {
	t.Parallel()
	post := func(c UnitsControl, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/agents/a/units/repair", strings.NewReader(body))
		r.SetPathValue("id", "a")
		w := httptest.NewRecorder()
		unitsRoutes{u: c}.repair(w, r)
		return w
	}
	f := &fakeUnitsControl{}
	if w := post(f, `{"items":["unit:regulus-agent-apps.path"]}`); w.Code != http.StatusAccepted || f.node != "a" || len(f.items) != 1 {
		t.Errorf("accepted: %d %s %+v", w.Code, w.Body, f)
	}
	if w := post(f, `{nope`); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), codeInvalidJSON) {
		t.Errorf("bad body: %d %s", w.Code, w.Body)
	}
	f.err = &UnitsRefusal{Status: http.StatusConflict, Code: codeUnitsNotRepairable, Msg: "no"}
	if w := post(f, `{"items":["x"]}`); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), codeUnitsNotRepairable) {
		t.Errorf("refusal: %d %s", w.Code, w.Body)
	}
	f.err = ErrAgentNotFound
	if w := post(f, `{"items":["x"]}`); w.Code != http.StatusNotFound {
		t.Errorf("unknown: %d", w.Code)
	}
	if w := post(nil, `{}`); w.Code != http.StatusNotFound {
		t.Errorf("no control: %d", w.Code)
	}
}
