package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/CodexCircle/Regulus/internal/fleet"
)

// FailoverNotCapable is the status reported for any agent that has not reported
// failover capability in Hello (UX-2: never assume or display "ok" when unknown).
const FailoverNotCapable = "not failover-capable"

// FailoverAgentStatus describes one agent's readiness for hub failover.
type FailoverAgentStatus struct {
	ID              string `json:"id"`
	Name            string `json:"name,omitempty"`
	Connected       bool   `json:"connected"`
	FailoverCapable bool   `json:"failover_capable"`
	Status          string `json:"status"`
	Reason          string `json:"reason,omitempty"`
}

// FailoverReadinessReport is the pre-flight view returned by
// GET /api/redundancy/readiness (#1074).
type FailoverReadinessReport struct {
	Ready  bool                  `json:"ready"`
	Agents []FailoverAgentStatus `json:"agents"`
}

// FailoverReadiness inspects all enrolled and connected agents and marks any
// agent that has not reported FailoverCapable as "not failover-capable".
func FailoverReadiness(ctx context.Context, src AgentSource) (FailoverReadinessReport, error) {
	report := FailoverReadinessReport{
		Ready:  true,
		Agents: []FailoverAgentStatus{},
	}
	if src == nil {
		return report, nil
	}

	connected := make(map[string]AgentInfo)
	for _, a := range src.Agents() {
		connected[a.ID] = a
	}

	var enrolled []fleet.Agent
	if reg, ok := src.(registrySource); ok {
		var err error
		enrolled, err = reg.Registry(ctx)
		if err != nil {
			return FailoverReadinessReport{}, err
		}
	}

	seen := make(map[string]bool)
	for _, e := range enrolled {
		if e.Revoked {
			continue
		}
		seen[e.ID] = true
		info, isConn := connected[e.ID]
		st := FailoverAgentStatus{
			ID:        e.ID,
			Name:      e.Name,
			Connected: isConn,
		}
		if !isConn {
			st.Status = FailoverNotCapable
			st.Reason = "agent is offline and has not reported failover capability"
			report.Ready = false
		} else if !info.FailoverCapable {
			st.Status = FailoverNotCapable
			st.Reason = "agent release does not verify signed hub announcements and revocations"
			report.Ready = false
		} else {
			st.FailoverCapable = true
			st.Status = "ready"
		}
		report.Agents = append(report.Agents, st)
	}

	for id, info := range connected {
		if seen[id] {
			continue
		}
		st := FailoverAgentStatus{
			ID:              id,
			Connected:       true,
			FailoverCapable: info.FailoverCapable,
		}
		if !info.FailoverCapable {
			st.Status = FailoverNotCapable
			st.Reason = "agent release does not verify signed hub announcements and revocations"
			report.Ready = false
		} else {
			st.Status = "ready"
		}
		report.Agents = append(report.Agents, st)
	}

	slices.SortFunc(report.Agents, func(a, b FailoverAgentStatus) int {
		return strings.Compare(a.ID, b.ID)
	})
	return report, nil
}

func redundancyReadinessHandler(src AgentSource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		report, err := FailoverReadiness(r.Context(), src)
		if err != nil {
			writeInternal(w)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(report)
	}
}
