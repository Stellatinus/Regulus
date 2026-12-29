package hub

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

func osReleaseHeartbeat(supported bool) *agentv1.AgentMessage {
	return &agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Heartbeat{Heartbeat: &agentv1.Heartbeat{
		SentAt: timestamppb.Now(), OsRelease: &agentv1.OsReleaseState{Supported: supported},
	}}}
}

func osReleaseOf(h *Hub, id string) OsReleaseReport {
	for _, a := range h.Agents() {
		if a.ID == id {
			return a.OsRelease
		}
	}
	return OsReleaseReport{}
}

// answerOsRelease plays the agent: it answers the next OsReleaseCheck with res.
func answerOsRelease(t *testing.T, stream agentv1.AgentService_ConnectClient, res *agentv1.CommandResult) <-chan *agentv1.OsReleaseCheck {
	t.Helper()
	got := make(chan *agentv1.OsReleaseCheck, 4)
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
			r := &agentv1.CommandResult{CommandId: cmd.GetId(), Success: false, Error: "unsupported command"}
			if c := cmd.GetOsReleaseCheck(); c != nil {
				got <- c
				r = &agentv1.CommandResult{CommandId: cmd.GetId(), Success: res.GetSuccess(), Error: res.GetError(), Code: res.GetCode(), Args: res.GetArgs()}
			}
			_ = stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_CommandResult{CommandResult: r}})
		}
	}()
	return got
}

// An agent that reports nothing (an older one) has no capability: the node API
// leaves the field out and the dashboard says "not reported", never "up to date".
func TestAnAgentThatReportsNoOsReleaseHasNone(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	stream, _ := register(t, h, "old")
	if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Heartbeat{Heartbeat: &agentv1.Heartbeat{SentAt: timestamppb.Now()}}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "heartbeat", func() bool { return !h.Agents()[0].LastHeartbeat.IsZero() })
	if j := toAgentJSON(h.Agents()[0], time.Now(), time.Minute); j.OsRelease != nil {
		t.Errorf("the node API shows %+v for an agent that reported nothing", j.OsRelease)
	}
	_, err := h.CheckOsRelease(context.Background(), "old")
	var ref *OsReleaseRefusal
	if !errors.As(err, &ref) || ref.Code != codeOsReleaseNotReported {
		t.Fatalf("a check of an old agent: %v", err)
	}
}

func TestCheckOsReleaseSendsTheFixedCommandAndReadsTheAnswer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		res  *agentv1.CommandResult
		want OsReleaseResult
	}{
		{"none", &agentv1.CommandResult{Success: true, Code: "none", Args: map[string]string{"current": "22.04"}}, OsReleaseResult{Current: "22.04"}},
		{"available", &agentv1.CommandResult{Success: true, Code: "available", Args: map[string]string{"current": "22.04", "version": "24.04.1 LTS"}}, OsReleaseResult{Newer: true, Current: "22.04", Version: "24.04.1 LTS"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := startHub(t)
			stream, _ := register(t, h, "a")
			if err := stream.Send(osReleaseHeartbeat(true)); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "report", func() bool { return osReleaseOf(h, "a").Supported })
			if j := toAgentJSON(h.Agents()[0], time.Now(), time.Minute).OsRelease; j == nil || !j.Supported {
				t.Fatalf("node API = %+v", j)
			}
			got := answerOsRelease(t, stream, tc.res)
			res, err := h.CheckOsRelease(context.Background(), "a")
			if err != nil || res != tc.want {
				t.Fatalf("res = %+v, err = %v", res, err)
			}
			if len(got) != 1 {
				t.Fatalf("the agent got %d commands", len(got))
			}
		})
	}
}

func TestCheckOsReleaseRefusals(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	stream, _ := register(t, h, "deb")
	if err := stream.Send(osReleaseHeartbeat(false)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "report", func() bool { return osReleaseOf(h, "deb").Reported })
	got := answerOsRelease(t, stream, &agentv1.CommandResult{Success: true, Code: "none"})
	var ref *OsReleaseRefusal
	if _, err := h.CheckOsRelease(context.Background(), "deb"); !errors.As(err, &ref) || ref.Code != codeOsReleaseNoTool {
		t.Errorf("a machine without the tool: %v", err)
	}
	if _, err := h.CheckOsRelease(context.Background(), "nobody"); !errors.Is(err, ErrAgentNotFound) {
		t.Errorf("an unknown server: %v", err)
	}
	select {
	case c := <-got:
		t.Errorf("a refused check reached the agent: %v", c)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestCheckOsReleaseFailureAndTooOldAgent(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	stream, _ := register(t, h, "a")
	if err := stream.Send(osReleaseHeartbeat(true)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "report", func() bool { return osReleaseOf(h, "a").Supported })
	answerOsRelease(t, stream, &agentv1.CommandResult{Success: false, Code: "failed", Error: "Could not reach the server"})
	var ref *OsReleaseRefusal
	if _, err := h.CheckOsRelease(context.Background(), "a"); !errors.As(err, &ref) || ref.Code != codeOsReleaseFailed || !strings.Contains(ref.Msg, "reach") {
		t.Errorf("a failure: %v", err)
	}
}

func TestCheckOsReleaseRunsOnePerNode(t *testing.T) {
	t.Parallel()
	var r osReleaseRuns
	if !r.start("a") || r.start("a") || !r.start("b") {
		t.Fatal("a second check on the same node must be refused")
	}
	r.end("a")
	if !r.start("a") {
		t.Fatal("a check can start again once the first ended")
	}
}

type fakeOsRelease struct {
	res OsReleaseResult
	err error
}

func (f fakeOsRelease) CheckOsRelease(context.Context, string) (OsReleaseResult, error) {
	return f.res, f.err
}

func TestOsReleaseRoute(t *testing.T) {
	t.Parallel()
	post := func(c OsReleaseControl) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/agents/a/os-release/check", strings.NewReader("{}"))
		r.SetPathValue("id", "a")
		w := httptest.NewRecorder()
		osReleaseRoutes{c: c}.check(w, r)
		return w
	}
	if w := post(nil); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), codeOsReleaseUnavailable) {
		t.Errorf("no control: %d %s", w.Code, w.Body)
	}
	if w := post(fakeOsRelease{res: OsReleaseResult{Newer: true, Version: "24.04"}}); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"version":"24.04"`) {
		t.Errorf("ok: %d %s", w.Code, w.Body)
	}
	if w := post(fakeOsRelease{err: &OsReleaseRefusal{Status: 409, Code: codeOsReleaseBusy, Msg: "busy"}}); w.Code != 409 || !strings.Contains(w.Body.String(), codeOsReleaseBusy) {
		t.Errorf("refusal: %d %s", w.Code, w.Body)
	}
	if w := post(fakeOsRelease{err: ErrAgentNotFound}); w.Code != http.StatusNotFound {
		t.Errorf("not found: %d", w.Code)
	}
}
