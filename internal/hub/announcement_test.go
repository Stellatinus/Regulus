package hub

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/fleet"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/protocol"
)

type readinessTestSource struct {
	agents   []AgentInfo
	enrolled []fleet.Agent
}

func (s readinessTestSource) Agents() []AgentInfo                             { return s.agents }
func (s readinessTestSource) StaleAfter() time.Duration                       { return time.Minute }
func (s readinessTestSource) Metrics(string) ([]MetricsSample, bool)          { return nil, false }
func (s readinessTestSource) Subscribe() (<-chan []byte, func())              { return nil, func() {} }
func (s readinessTestSource) Registry(context.Context) ([]fleet.Agent, error) { return s.enrolled, nil }

func TestFailoverReadinessEndpoint(t *testing.T) {
	t.Parallel()
	src := readinessTestSource{
		enrolled: []fleet.Agent{
			{ID: "agent-capable", Name: "alpha"},
			{ID: "agent-legacy", Name: "beta"},
			{ID: "agent-offline", Name: "gamma"},
			{ID: "agent-revoked", Name: "delta", Revoked: true},
		},
		agents: []AgentInfo{
			{ID: "agent-capable", FailoverCapable: true},
			{ID: "agent-legacy", FailoverCapable: false},
		},
	}

	h := NewHandler(Deps{Agents: src})
	req := httptest.NewRequest(http.MethodGet, "/api/redundancy/readiness", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var report FailoverReadinessReport
	if err := json.NewDecoder(rec.Body).Decode(&report); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if report.Ready {
		t.Fatal("expected Ready=false when legacy or offline agents exist")
	}
	if len(report.Agents) != 3 {
		t.Fatalf("len(Agents) = %d, want 3 (revoked excluded): %+v", len(report.Agents), report.Agents)
	}

	byID := map[string]FailoverAgentStatus{}
	for _, a := range report.Agents {
		byID[a.ID] = a
	}
	if byID["agent-capable"].Status != "ready" || !byID["agent-capable"].FailoverCapable {
		t.Fatalf("agent-capable = %+v", byID["agent-capable"])
	}
	if byID["agent-legacy"].Status != FailoverNotCapable || byID["agent-legacy"].FailoverCapable {
		t.Fatalf("agent-legacy = %+v", byID["agent-legacy"])
	}
	if byID["agent-offline"].Status != FailoverNotCapable || byID["agent-offline"].Connected {
		t.Fatalf("agent-offline = %+v", byID["agent-offline"])
	}

	// When all active agents report FailoverCapable, Ready is true.
	srcAllReady := readinessTestSource{
		enrolled: []fleet.Agent{{ID: "agent-capable", Name: "alpha"}},
		agents:   []AgentInfo{{ID: "agent-capable", FailoverCapable: true}},
	}
	repReady, err := FailoverReadiness(context.Background(), srcAllReady)
	if err != nil {
		t.Fatal(err)
	}
	if !repReady.Ready || len(repReady.Agents) != 1 || repReady.Agents[0].Status != "ready" {
		t.Fatalf("unexpected ready report: %+v", repReady)
	}
}

func TestRegisterTracksFailoverCapable(t *testing.T) {
	t.Parallel()
	s := newAgentServer(slog.Default())
	s1 := s.register("old-agent", &agentv1.Hello{
		ProtocolVersion: protocol.MinSupported,
		AgentVersion:    "0.9.0",
		FailoverCapable: false,
	}, protocol.MinSupported, "", false)
	defer s.unregister(s1)

	s2 := s.register("new-agent", &agentv1.Hello{
		ProtocolVersion: protocol.MinSupported,
		AgentVersion:    "1.0.0",
		FailoverCapable: true,
	}, protocol.MinSupported, "", false)
	defer s.unregister(s2)

	rep, err := FailoverReadiness(context.Background(), readinessTestSource{agents: s.agents()})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Ready {
		t.Fatal("expected Ready=false because old-agent is not failover-capable")
	}
	byID := map[string]FailoverAgentStatus{}
	for _, a := range rep.Agents {
		byID[a.ID] = a
	}
	if byID["old-agent"].Status != FailoverNotCapable {
		t.Fatalf("old-agent = %+v", byID["old-agent"])
	}
	if byID["new-agent"].Status != "ready" {
		t.Fatalf("new-agent = %+v", byID["new-agent"])
	}
}
