package hub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPlannedStateTransitions(t *testing.T) {
	t.Parallel()
	now := time.Now()
	cases := []struct {
		name      string
		s         plannedStop
		connected bool
		want      string
	}{
		{"shutdown asked, still connected", plannedStop{Action: PowerShutdown, At: now}, true, PowerShuttingDown},
		{"shutdown, gone", plannedStop{Action: PowerShutdown, At: now, Gone: true}, false, PowerOff},
		{"shutdown, disconnected before the mark", plannedStop{Action: PowerShutdown, At: now}, false, PowerOff},
		{"restart in progress", plannedStop{Action: PowerRestart, At: now}, false, PowerRestarting},
		{"restart past the limit and still away", plannedStop{Action: PowerRestart, At: now.Add(-restartLimit - time.Second)}, false, PowerRestartTimeout},
		{"restart past the limit but connected", plannedStop{Action: PowerRestart, At: now.Add(-restartLimit - time.Second)}, true, PowerRestarting},
	}
	for _, c := range cases {
		if got := plannedState(c.s, c.connected, now); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPowerStateConnChanged(t *testing.T) {
	t.Parallel()
	p := newPowerState()
	p.planned["a"] = &plannedStop{Action: PowerRestart, At: time.Now()}
	// Connecting again before it was seen to go away does not end the stop: the
	// connection that is still open is the old one.
	p.connChanged("a", true)
	if _, ok := p.stopFor("a"); !ok {
		t.Fatal("a connect before the disconnect ended the planned stop")
	}
	p.connChanged("a", false)
	if s, _ := p.stopFor("a"); !s.Gone {
		t.Fatal("a disconnect was not remembered")
	}
	p.connChanged("a", true)
	if _, ok := p.stopFor("a"); ok {
		t.Fatal("the node is back and the stop is still planned")
	}
	// A node nobody asked to stop is not tracked.
	p.connChanged("b", false)
	if _, ok := p.stopFor("b"); ok {
		t.Fatal("an unplanned disconnect was recorded as a planned stop")
	}
}

func TestRestartInProgress(t *testing.T) {
	t.Parallel()
	now := time.Now()
	p := newPowerState()
	p.planned["a"] = &plannedStop{Action: PowerRestart, At: now}
	p.planned["b"] = &plannedStop{Action: PowerShutdown, At: now}
	if by := p.restartInProgress("c", now); by != "a" {
		t.Fatalf("got %q, want a", by)
	}
	if by := p.restartInProgress("a", now); by != "" {
		t.Fatalf("the server itself is not another restart: got %q", by)
	}
	p.planned["a"] = &plannedStop{Action: PowerRestart, At: now.Add(-restartLimit - time.Second)}
	if by := p.restartInProgress("c", now); by != "" {
		t.Fatalf("a restart past the limit is not in progress: got %q", by)
	}
}

func TestPowerRefusalCodesAreKnown(t *testing.T) {
	t.Parallel()
	known := map[string]bool{}
	for _, c := range powerCodes() {
		known[c] = true
	}
	for _, reason := range []string{
		powerReasonOffline, powerReasonUpdateOnly, powerReasonTooOld, powerReasonNoHelper,
		powerReasonDisabled, powerReasonBusy, powerReasonPlannedState, powerReasonUpdate, "something else",
	} {
		r := powerRefusal(reason)
		if !known[r.Code] {
			t.Errorf("reason %q gives code %q, which is not in powerCodes", reason, r.Code)
		}
		if r.Status != http.StatusConflict || r.Msg == "" || r.Audit != reason {
			t.Errorf("reason %q: bad refusal %+v", reason, r)
		}
	}
}

type fakePower struct {
	status PowerStatus
	err    error
	got    []PowerRequest
	denied []string
}

func (f *fakePower) PowerStatus(context.Context, string) (PowerStatus, error) { return f.status, f.err }
func (f *fakePower) Power(_ context.Context, r PowerRequest) error {
	f.got = append(f.got, r)
	return f.err
}
func (f *fakePower) Wake(_ context.Context, id, user string) error {
	f.got = append(f.got, PowerRequest{Action: PowerWake, NodeID: id, User: user})
	return f.err
}
func (f *fakePower) PowerDenied(_ *http.Request, reason string) { f.denied = append(f.denied, reason) }

func TestPowerRoutes(t *testing.T) {
	t.Parallel()
	do := func(pr powerRoutes, h http.HandlerFunc, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/agents/n1/shutdown", strings.NewReader(body))
		req.SetPathValue("id", "n1")
		w := httptest.NewRecorder()
		h(w, req)
		return w
	}

	t.Run("not wired answers power_unavailable", func(t *testing.T) {
		pr := powerRoutes{}
		w := do(pr, pr.do(PowerRestart), "")
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), codePowerUnavailable) {
			t.Fatalf("got %d %s", w.Code, w.Body)
		}
	})
	t.Run("the body reaches the hub and 202 is the answer", func(t *testing.T) {
		f := &fakePower{}
		pr := powerRoutes{f}
		w := do(pr, pr.do(PowerShutdown), `{"confirm_name":"web-1","confirm_hub":true}`)
		if w.Code != http.StatusAccepted {
			t.Fatalf("got %d %s", w.Code, w.Body)
		}
		if len(f.got) != 1 || f.got[0].Action != PowerShutdown || f.got[0].ConfirmName != "web-1" || !f.got[0].ConfirmHub || f.got[0].NodeID != "n1" {
			t.Fatalf("request: %+v", f.got)
		}
	})
	t.Run("an empty body is {}", func(t *testing.T) {
		f := &fakePower{}
		pr := powerRoutes{f}
		if w := do(pr, pr.do(PowerRestart), ""); w.Code != http.StatusAccepted {
			t.Fatalf("got %d %s", w.Code, w.Body)
		}
	})
	t.Run("bad JSON is 400", func(t *testing.T) {
		pr := powerRoutes{&fakePower{}}
		if w := do(pr, pr.do(PowerRestart), "{nope"); w.Code != http.StatusBadRequest {
			t.Fatalf("got %d", w.Code)
		}
	})
	t.Run("a refusal carries its code", func(t *testing.T) {
		pr := powerRoutes{&fakePower{err: powerRefusal(powerReasonOffline)}}
		w := do(pr, pr.do(PowerRestart), "")
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), codePowerOffline) {
			t.Fatalf("got %d %s", w.Code, w.Body)
		}
	})
	t.Run("an unknown node is 404", func(t *testing.T) {
		pr := powerRoutes{&fakePower{err: ErrAgentNotFound}}
		if w := do(pr, pr.do(PowerRestart), ""); w.Code != http.StatusNotFound {
			t.Fatalf("got %d", w.Code)
		}
		req := httptest.NewRequest(http.MethodGet, "/api/agents/n1/power", nil)
		req.SetPathValue("id", "n1")
		w := httptest.NewRecorder()
		pr.status(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("status: got %d", w.Code)
		}
	})
	t.Run("status shows the state and the hub flag", func(t *testing.T) {
		at := time.Now()
		pr := powerRoutes{&fakePower{status: PowerStatus{
			Available: true, State: PowerRestarting, By: "ann", At: at, IsHub: true,
			RebootRequired: true,
			Window:         &PowerWindow{Start: "03:00", End: "05:00", Open: false},
			Apps:           []PowerApp{{ID: "plex", Title: "Plex", Status: "running"}},
			AppsReported:   true,
			RestartBlocked: powerReasonAnotherRestart,
		}}}
		req := httptest.NewRequest(http.MethodGet, "/api/agents/n1/power", nil)
		req.SetPathValue("id", "n1")
		w := httptest.NewRecorder()
		pr.status(w, req)
		b := w.Body.String()
		for _, want := range []string{
			`"state":"restarting"`, `"is_hub":true`, `"by":"ann"`,
			`"reboot_required":true`, `"window":{"start":"03:00","end":"05:00","open":false}`,
			`"apps":[{"id":"plex","title":"Plex","status":"running"}]`, `"apps_reported":true`,
			`"restart_blocked":"another_restart"`,
		} {
			if !strings.Contains(b, want) {
				t.Errorf("missing %s in %s", want, b)
			}
		}
		if w.Code != 200 {
			t.Fatalf("got %d %s", w.Code, b)
		}
	})
}
