package hub

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/automation"
)

const automationTickEvery = 30 * time.Second

func (h *Hub) initAutomationEngine() {
	if h.automations == nil {
		return
	}
	h.automationEngine = automation.NewEngine(automation.EngineDeps{
		Store:        h.automations,
		Nodes:        hubAutomationNodes{h: h},
		Perms:        h.auth,
		Actions:      hubAutomationActions{h: h},
		Audit:        hubAutomationAuditor{h: h},
		Queued:       true,
		Requirements: hubAutomationRequirements{h: h},
	})
}

func (h *Hub) runAutomations(ctx context.Context) {
	if h.automationEngine == nil {
		return
	}
	var work sync.WaitGroup
	work.Add(1)
	go func() {
		defer work.Done()
		h.automationEngine.Work(ctx)
	}()
	defer work.Wait()
	tick := time.NewTicker(automationTickEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if h.demoted.Load() {
				continue
			}
			_, _ = h.automationEngine.TickSchedule(ctx, now)
		}
	}
}

// automationFireTimeout bounds matching and queuing the runs of one event.
const automationFireTimeout = 10 * time.Second

// fireAutomationAlert and fireAutomationEvent only queue the runs, so the
// source of the event is never held up. They have a context of their own: the
// run that just ended may have been stopped.
func (h *Hub) fireAutomationAlert(kind, condition, ref string) {
	if h.automationEngine == nil || h.demoted.Load() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), automationFireTimeout)
	defer cancel()
	_, _ = h.automationEngine.FireAlert(ctx, kind, condition, ref, time.Now())
}

// fireAutomationEvent is fireAutomationAlert for a system event.
func (h *Hub) fireAutomationEvent(kind, param, ref string) {
	if h.automationEngine == nil || h.demoted.Load() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), automationFireTimeout)
	defer cancel()
	_, _ = h.automationEngine.FireEvent(ctx, kind, param, ref, time.Now())
}

type hubAutomationNodes struct {
	h *Hub
}

func (n hubAutomationNodes) Nodes(ctx context.Context) ([]automation.NodeSnapshot, error) {
	connected := map[string]AgentInfo{}
	for _, a := range n.h.agents.agents() {
		connected[a.ID] = a
	}
	var out []automation.NodeSnapshot
	// Built-in local hub node.
	localRole := "hub"
	localName := BuiltinAgentID
	if info, ok := connected[BuiltinAgentID]; ok && info.System.GetHostname() != "" {
		localName = info.System.GetHostname()
	}
	out = append(out, automation.NodeSnapshot{
		ID:        BuiltinAgentID,
		Name:      localName,
		Role:      localRole,
		Connected: true,
	})
	if n.h.fleet != nil {
		reg, err := n.h.fleet.Agents(ctx)
		if err != nil {
			return nil, err
		}
		for _, r := range reg {
			if r.Revoked || r.ID == BuiltinAgentID {
				continue
			}
			name := r.Name
			if name == "" {
				name = r.Hostname
			}
			if name == "" {
				name = r.ID
			}
			_, isConn := connected[r.ID]
			out = append(out, automation.NodeSnapshot{
				ID:        r.ID,
				Name:      name,
				Role:      "agent",
				Connected: isConn,
			})
		}
	}
	return out, nil
}

type hubAutomationActions struct {
	h *Hub
}

func (a hubAutomationActions) Notify(_ context.Context, automationName, detail string) error {
	if a.h.notifier == nil {
		return fmt.Errorf("notifier not available")
	}
	a.h.notifier.SendAutomation(automationName, detail)
	return nil
}

func (a hubAutomationActions) RunNodeUpdates(ctx context.Context, nodeIDs []string, all bool) (string, error) {
	if all {
		var can []string
		for _, id := range nodeIDs {
			if info, ok := a.h.agentInfo(id); ok && !info.UpdateOnly && info.Apt.GetSupported() {
				can = append(can, id)
			}
		}
		if nodeIDs = can; len(nodeIDs) == 0 {
			return "nothing_to_upgrade", nil
		}
	}
	// Enabling, with its step-up, is the administrator's yes. The other checks
	// of an upgrade by hand apply; stale package lists are refreshed first (#1298).
	opts := AptApplyOptions{Agents: nodeIDs, Scope: AptScopeAll, Confirm: true, fromAutomation: true}
	_, err := a.h.StartAptApply(ctx, "automation", opts)
	var stale *AptRefreshError
	if errors.As(err, &stale) {
		if rerr := a.h.RefreshAndWaitApt(ctx, "automation", stale.Servers); rerr != nil {
			return "apt_lists_stale", rerr
		}
		_, err = a.h.StartAptApply(ctx, "automation", opts)
	}
	switch {
	case errors.Is(err, ErrAptNothing):
		return "nothing_to_upgrade", nil
	case errors.As(err, &stale):
		return "apt_lists_stale", err
	case err != nil:
		return "", err
	}
	return "updates_started", nil
}

func (a hubAutomationActions) AppStart(ctx context.Context, nodeID, appID string) error {
	// The same refusal as by hand (NODE-1).
	if err := a.h.CheckApp(nodeID); err != nil {
		return err
	}
	mgr, err := a.h.AppsFor(ctx, nodeID)
	if err != nil {
		return err
	}
	_, err = mgr.Start(ctx, "automation", appID)
	return err
}

func (a hubAutomationActions) AppStop(ctx context.Context, nodeID, appID string) error {
	mgr, err := a.h.AppsFor(ctx, nodeID)
	if err != nil {
		return err
	}
	_, err = mgr.Stop(ctx, "automation", appID)
	return err
}

func (a hubAutomationActions) AppUpdate(ctx context.Context, nodeID, appID string) error {
	if err := a.h.CheckApp(nodeID); err != nil {
		return err
	}
	mgr, err := a.h.AppsFor(ctx, nodeID)
	if err != nil {
		return err
	}
	if appID == "" {
		return nil
	}
	_, err = mgr.Start(ctx, "automation", appID)
	return err
}

type hubAutomationAuditor struct {
	h *Hub
}

func (a hubAutomationAuditor) Audit(ctx context.Context, actor, event, target, detail string) {
	if a.h.auth != nil {
		a.h.auth.Record(ctx, actor, event, target, detail)
	}
}

func formatPermissionsDetail(perms []string) string {
	if len(perms) == 0 {
		return "permissions: none"
	}
	return "permissions: " + strings.Join(perms, ", ")
}

type hubAutomationRequirements struct {
	h *Hub
}

func (r hubAutomationRequirements) Check(ctx context.Context, req automation.Requirement) (bool, bool, error) {
	switch req.Kind {
	case "app":
		mgr, err := r.h.AppsFor(ctx, req.Node)
		if err != nil {
			return false, false, err
		}
		ov := mgr.Overview(ctx)
		for _, a := range ov.Apps {
			if a.ID != req.Name {
				continue
			}
			switch a.Status {
			case "running":
				return true, true, nil
			case "stopped", "missing":
				return false, true, nil
			case "partial", "unhealthy":
				// On, and not as it should be: neither off nor to be stopped.
				return false, true, automation.ErrDegraded
			}
			return false, false, nil
		}
		return false, false, fmt.Errorf("app %q not found on %q", req.Name, req.Node)
	case "plugin":
		if req.Node != BuiltinAgentID && req.Node != "local" {
			return false, false, nil
		}
		hp := r.h.HubPlugins()
		for _, p := range hp.Plugins {
			if p.ID == req.Name {
				return p.State == "running", true, nil
			}
		}
		return false, false, fmt.Errorf("plugin %q not found on hub", req.Name)
	default:
		// container / service inspection not yet exposed uniformly
		return false, false, nil
	}
}

func (r hubAutomationRequirements) Start(ctx context.Context, req automation.Requirement) error {
	switch req.Kind {
	case "app":
		// The same refusal as by hand (NODE-1).
		if err := r.h.CheckApp(req.Node); err != nil {
			return fmt.Errorf("%w: %w", automation.ErrNotStarted, err)
		}
		mgr, err := r.h.AppsFor(ctx, req.Node)
		if err != nil {
			return fmt.Errorf("%w: %w", automation.ErrNotStarted, err)
		}
		_, err = mgr.Start(ctx, "automation", req.Name)
		// These are refused before anything is asked of the helper. Any other
		// failure (a timeout, a lost connection) may still have started it.
		for _, code := range []string{apps.ErrNodeTooOld, apps.ErrHelperMissing, apps.ErrNotFound} {
			if apps.IsCode(err, code) {
				return fmt.Errorf("%w: %w", automation.ErrNotStarted, err)
			}
		}
		return err
	default:
		return fmt.Errorf("%w: starting requirement kind %q is not supported", automation.ErrNotStarted, req.Kind)
	}
}

func (r hubAutomationRequirements) Stop(ctx context.Context, req automation.Requirement) error {
	switch req.Kind {
	case "app":
		mgr, err := r.h.AppsFor(ctx, req.Node)
		if err != nil {
			return err
		}
		_, err = mgr.Stop(ctx, "automation", req.Name)
		return err
	default:
		return fmt.Errorf("stopping requirement kind %q is not supported", req.Kind)
	}
}
