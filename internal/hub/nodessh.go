package hub

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/fleet"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/nodessh"
)

// nodessh.go is the hub's side of the SSH access of a node (docs/node-access.md,
// "Revision of 2026-12-02"): what an agent hands over (SshEnrolled), what it
// reports in every heartbeat (SshAccess), the state the API shows, and
// GET /api/agents/{id}/ssh. The tunnel is in tunnel.go, the terminal in
// terminal.go.

// SSH states of a node, as GET /api/agents/{id}/ssh shows them.
const (
	// SSHOff: the node did not turn SSH access on, or turned it off.
	SSHOff = "off"
	// SSHOn: the node has it on and the hub holds the key.
	SSHOn = "on"
	// SSHKeyMissing: the node says it is on and the hub has no key yet (the
	// handover did not arrive, or the hub could not store it).
	SSHKeyMissing = "key_missing"
	// SSHUnsupported: the agent is too old to know SSH access.
	SSHUnsupported = "unsupported"
)

// SSHReport is what an agent said about its SSH access in its last heartbeat.
type SSHReport struct {
	// Reported is false until a heartbeat carried the state: an agent older
	// than this feature never sends it.
	Reported bool
	Enabled  bool
	Username string
	// Sshd is the state of the node's OpenSSH server ("missing", "stopped",
	// "running"); empty when the agent did not say (#697).
	Sshd string
}

// SSHStatus is the SSH state of a node for the API. It never holds key
// material.
type SSHStatus struct {
	State    string
	Username string
	// Since is when the hub stored the key; zero unless the state is on.
	Since time.Time
	// Sshd is what the node reported about its OpenSSH server while it is
	// connected and the state is not on; empty otherwise (#697).
	Sshd string
}

// defaultSSHEnrollGap is the least time between two handovers from one agent
// connection; an agent is a remote machine and each one is a database write
// and an audit entry (agentServer.sshGap holds the value in force).
const defaultSSHEnrollGap = 10 * time.Second

// sshWorkTimeout bounds the storing of a handover and the answer to it.
const sshWorkTimeout = 30 * time.Second

// storeSSHReportLocked keeps the SSH state an agent reported in a heartbeat.
// The caller holds s.mu, in the same critical section that records the
// heartbeat time (see sshReport).
func (s *agentServer) storeSSHReportLocked(sess *session, a *agentv1.SshAccess) {
	if a == nil || sess.info.UpdateOnly {
		return
	}
	sess.info.SSH = SSHReport{Reported: true, Enabled: a.GetEnabled(), Username: cleanText(a.GetUsername()), Sshd: knownSshd(a.GetSshd())}
}

// noteSSHAccess acts on the SSH state an agent reported in a heartbeat, after
// storeSSHReportLocked kept it. It runs on the serve goroutine of the session
// and never waits.
func (s *agentServer) noteSSHAccess(sess *session, a *agentv1.SshAccess) {
	if a == nil || sess.info.UpdateOnly {
		return
	}
	if a.GetEnabled() {
		sess.sshOffDone = false
		return
	}
	// The node turned it off (or never had it on): a key the hub still holds
	// is of no use and goes. Once per stretch of reports saying off, so a node
	// that stays off does not cost a query per heartbeat.
	if s.sshOff != nil && !sess.sshOffDone {
		sess.sshOffDone = true
		id := sess.info.ID
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), sshWorkTimeout)
			defer cancel()
			s.sshOff(ctx, id)
		}()
	}
}

// knownSshd keeps the three states of the node's sshd and drops any other text
// an agent may send.
func knownSshd(s string) string {
	switch s {
	case "missing", "stopped", "running":
		return s
	}
	return ""
}

// startSSHEnrolled handles a handover from the agent of the session. The agent
// is the one whose certificate opened the stream, never an id in the message.
// The work runs on a goroutine, because its answer goes out through the same
// loop that called this.
func (s *agentServer) startSSHEnrolled(sess *session, e *agentv1.SshEnrolled) {
	if s.sshEnrolled == nil || sess.info.UpdateOnly || e == nil {
		return
	}
	now := time.Now()
	if now.Sub(sess.sshLastEnroll) < time.Duration(s.sshGap.Load()) {
		s.log.Warn("an agent handed over its SSH access again too soon; ignored", "agent", sess.info.ID)
		clear(e.PrivateKey)
		return
	}
	sess.sshLastEnroll = now
	sess.sshOffDone = false
	if !sess.sshBusy.CompareAndSwap(false, true) {
		clear(e.PrivateKey)
		return
	}
	id := sess.info.ID
	go func() {
		defer clear(e.PrivateKey)
		ctx, cancel := context.WithTimeout(context.Background(), sshWorkTimeout)
		defer cancel()
		pub, err := func() (string, error) {
			defer sess.sshBusy.Store(false)
			return s.sshEnrolled(ctx, id, e)
		}()
		if err != nil {
			// The reason never holds key material (nodessh.Check).
			s.log.Warn("an agent's SSH access was refused", "agent", id, "reason", err)
			return
		}
		cmd := &agentv1.Command{Kind: &agentv1.Command_SshEnrolledAck{SshEnrolledAck: &agentv1.SshEnrolledAck{PublicKey: pub}}}
		if _, err := s.sendCommand(ctx, id, cmd); err != nil {
			s.log.Warn("could not confirm an SSH handover to the agent; it will send it again", "agent", id, "err", err)
		}
	}()
}

// sshReport returns what the connected agent said about its SSH access, and
// whether it is connected and has sent a heartbeat.
func (s *agentServer) sshReport(id string) (r SSHReport, connected, beat bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[id]
	if sess == nil {
		return SSHReport{}, false, false
	}
	return sess.info.SSH, true, !sess.info.LastHeartbeat.IsZero() || sess.info.UpdateOnly
}

// storeSSHEnrolled checks and stores what a node handed over, and records it.
// It returns the public key to confirm.
func (h *Hub) storeSSHEnrolled(ctx context.Context, agentID string, e *agentv1.SshEnrolled) (string, error) {
	c, err := nodessh.Check(nodessh.Enrollment{
		Username: e.GetUsername(), PublicKey: e.GetPublicKey(), PrivateKey: e.GetPrivateKey(),
		HostKey: e.GetHostKey(), Port: e.GetPort(),
	})
	if err != nil {
		return "", err
	}
	if err := h.nodessh.Save(ctx, agentID, c); err != nil {
		h.log.Error("storing the SSH access of a node", "agent", agentID, "err", err)
		return "", errors.New("the hub could not store the key")
	}
	h.auth.RecordCode(ctx, "", auth.EventNodeSSHEnabled, agentID, "account "+c.Username, auth.CodeNodeSSHEnabled, "account", c.Username)
	h.log.Info("a node handed over its SSH access", "agent", agentID, "account", c.Username)
	return c.PublicKey, nil
}

// dropSSHKey deletes the key of a node and records it, when the hub had one.
// reason names why in the log; the audit entry says only that it is off.
func (h *Hub) dropSSHKey(ctx context.Context, agentID, reason string) {
	deleted, err := h.nodessh.Delete(ctx, agentID)
	if err != nil {
		h.log.Error("deleting the SSH key of a node", "agent", agentID, "err", err)
		return
	}
	if !deleted {
		return
	}
	h.auth.RecordCode(ctx, "", auth.EventNodeSSHDisabled, agentID, "account "+nodessh.Username, auth.CodeNodeSSHDisabled, "account", nodessh.Username)
	h.log.Info("the SSH key of a node was deleted", "agent", agentID, "reason", reason)
	h.term.closeAgent(agentID, closeSSHDisabled)
}

// SSHStatus works out the SSH state of a node (see the constants). The hub's
// stored key and what the node reports are read together:
//
//   - connected, heartbeat seen, nothing reported: the agent is too old;
//   - reported off: off (a key still stored is being deleted);
//   - reported on: on when the hub has a key, key_missing when it has none;
//   - not connected: what the hub holds, on or off.
func (h *Hub) SSHStatus(ctx context.Context, agentID string) (SSHStatus, error) {
	info, err := h.nodessh.Info(ctx, agentID)
	stored := err == nil && info.State == nodessh.StateOn
	if err != nil && !errors.Is(err, nodessh.ErrNotFound) {
		return SSHStatus{}, err
	}
	report, connected, beat := h.agents.sshReport(agentID)
	st := SSHStatus{State: SSHOff, Username: nodessh.Username}
	switch {
	case connected && beat && !report.Reported:
		st.State = SSHUnsupported
	case connected && report.Reported && !report.Enabled:
		st.State = SSHOff
	case connected && report.Reported && report.Enabled && !stored:
		st.State = SSHKeyMissing
	case stored:
		st.State = SSHOn
	}
	if st.State == SSHOn {
		st.Since = info.UpdatedAt
		st.Username = info.Username
	} else if connected {
		st.Sshd = report.Sshd
	}
	return st, nil
}

// knownAgent reports whether the id is the built-in agent, a connected agent or
// an enrolled one.
func (h *Hub) knownAgent(ctx context.Context, id string) bool {
	if id == BuiltinAgentID || h.agents.connected(id) {
		return true
	}
	agents, err := h.fleet.Agents(ctx)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(agents, func(a fleet.Agent) bool { return a.ID == id })
}

type sshJSON struct {
	State    string     `json:"state"`
	Username string     `json:"username"`
	Since    *time.Time `json:"since,omitempty"`
	Sshd     string     `json:"sshd,omitempty"`
	// TerminalInsecure is true when the terminal would be refused for this
	// browser because it is on plain HTTP from another machine (#710); the
	// dashboard then shows the terminal off, with the reason, before any click.
	// The field is always in the answer, false too: a dashboard that does not
	// get it falls back to the page's own protocol, so an omitted false made it
	// show "The terminal needs HTTPS" even with the switch on in Settings,
	// Security.
	TerminalInsecure bool `json:"terminal_insecure"`
}

// sshHandler serves GET /api/agents/{id}/ssh: the SSH state of a node, never
// any key material.
func sshHandler(t TerminalControl) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if t == nil {
			writeJSONErrorCode(w, http.StatusNotFound, "the terminal is not available", codeTerminalUnavailable)
			return
		}
		id := r.PathValue("id")
		st, err := t.SSHStatus(r.Context(), id)
		switch {
		case errors.Is(err, ErrAgentNotFound):
			writeJSONErrorCode(w, http.StatusNotFound, "agent not found", codeAgentNotFound)
			return
		case err != nil:
			writeInternal(w)
			return
		}
		out := sshJSON{State: st.State, Username: st.Username, Sshd: st.Sshd, TerminalInsecure: t.InsecureTransport(r)}
		if !st.Since.IsZero() {
			s := st.Since.UTC()
			out.Since = &s
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}
