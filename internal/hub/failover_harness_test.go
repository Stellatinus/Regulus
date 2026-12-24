package hub

import (
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/pki"
)

// faultRule describes a fault injected between two simulated nodes.
type faultRule struct {
	cut       bool
	delay     time.Duration
	reorder   bool
	duplicate bool
}

// faultNetwork simulates message delivery between hubs and agents with
// configurable link cuts, delays, reordering, and duplication (#1090).
type faultNetwork struct {
	mu    sync.Mutex
	rules map[string]faultRule
	queue []netEnvelope
	rng   *rand.Rand
}

type netEnvelope struct {
	from      string
	to        string
	deliverAt time.Time
	kind      string
	ann       *pki.SignedHubAnnouncement
	term      uint64
}

func newFaultNetwork() *faultNetwork {
	return &faultNetwork{
		rules: make(map[string]faultRule),
		rng:   rand.New(rand.NewSource(42)),
	}
}

func linkKey(a, b string) string { return a + "->" + b }

func (n *faultNetwork) setRule(a, b string, r faultRule) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.rules[linkKey(a, b)] = r
}

func (n *faultNetwork) cutSymmetric(a, b string) {
	n.setRule(a, b, faultRule{cut: true})
	n.setRule(b, a, faultRule{cut: true})
}

func (n *faultNetwork) healSymmetric(a, b string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.rules, linkKey(a, b))
	delete(n.rules, linkKey(b, a))
}

func (n *faultNetwork) healAll() {
	n.mu.Lock()
	defer n.mu.Unlock()
	clear(n.rules)
}

func (n *faultNetwork) reachable(a, b string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return !n.rules[linkKey(a, b)].cut
}

func (n *faultNetwork) send(from, to, kind string, now time.Time, ann *pki.SignedHubAnnouncement, term uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	r := n.rules[linkKey(from, to)]
	if r.cut {
		return
	}
	deliverAt := now.Add(r.delay)
	if r.reorder {
		deliverAt = deliverAt.Add(time.Duration(n.rng.Intn(500)) * time.Millisecond)
	}
	env := netEnvelope{from: from, to: to, deliverAt: deliverAt, kind: kind, ann: ann, term: term}
	n.queue = append(n.queue, env)
	if r.duplicate {
		dup := env
		dup.deliverAt = deliverAt.Add(10 * time.Millisecond)
		n.queue = append(n.queue, dup)
	}
}

func (n *faultNetwork) drainDue(now time.Time) []netEnvelope {
	n.mu.Lock()
	defer n.mu.Unlock()
	var due, rest []netEnvelope
	for _, e := range n.queue {
		if !e.deliverAt.After(now) {
			due = append(due, e)
		} else {
			rest = append(rest, e)
		}
	}
	n.queue = rest
	return due
}

// simHub wraps a real FailoverDetector, noderole.Store, and signing key.
type simHub struct {
	id       string
	addr     string
	dir      string
	store    *noderole.Store
	detector *FailoverDetector
	key      *ecdsa.PrivateKey
	chain    [][]byte
	alive    bool
	writable bool
}

// simAgent wraps a real noderole.Store on an agent node.
type simAgent struct {
	id    string
	store *noderole.Store
}

// failoverGroup is the simulated cluster for #1090.
type failoverGroup struct {
	t        *testing.T
	net      *faultNetwork
	rootFP   string
	hub1     *simHub
	hub2     *simHub
	agents   []*simAgent
	agentIDs []string
	now      time.Time
	cfg      FailoverConfig
	// writesByTerm tracks which hub IDs accepted writes in each term (NODE-2).
	writesByTerm map[uint64]map[string]bool
	historyAnns  []*pki.SignedHubAnnouncement
}

func newFailoverGroup(t *testing.T, agentCount int) *failoverGroup {
	t.Helper()
	now := failoverT0
	ca, err := pki.LoadOrCreate(t.TempDir(), now)
	if err != nil {
		t.Fatalf("LoadOrCreate CA: %v", err)
	}

	makeHub := func(id, addr string, role noderole.Role) *simHub {
		dir := t.TempDir()
		st := noderole.State{
			Role:        role,
			Term:        1,
			ActiveHubID: "hub1",
			Hubs: []noderole.HubEndpoint{
				{ID: "hub1", Address: "10.0.0.1:8443"},
				{ID: "hub2", Address: "10.0.0.2:8443"},
			},
		}
		ns := noderole.NewStore(dir)
		if err := ns.Save(st); err != nil {
			t.Fatalf("save hub state: %v", err)
		}
		fs := FailoverState{Term: 1, ActiveHubID: "hub1"}
		if err := saveHarnessState(dir, fs); err != nil {
			t.Fatalf("save failover state: %v", err)
		}
		delKey, csr, err := pki.NewDelegationKey(id)
		if err != nil {
			t.Fatalf("NewDelegationKey: %v", err)
		}
		certDER, _, err := ca.SignDelegation(csr, id, now)
		if err != nil {
			t.Fatalf("SignDelegation: %v", err)
		}
		dca, err := pki.LoadDelegatedCA(certDER, ca.CertDER(), delKey, now)
		if err != nil {
			t.Fatalf("LoadDelegatedCA: %v", err)
		}
		srvCert, err := dca.ServerCertificate(now, "127.0.0.1", id+".local")
		if err != nil {
			t.Fatalf("ServerCertificate: %v", err)
		}
		cfg := DefaultFailoverConfig()
		d := NewFailoverDetector(id, fs, cfg, func(next FailoverState) error {
			return saveHarnessState(dir, next)
		})
		return &simHub{
			id:       id,
			addr:     addr,
			dir:      dir,
			store:    ns,
			detector: d,
			key:      srvCert.PrivateKey.(*ecdsa.PrivateKey),
			chain:    srvCert.Certificate,
			alive:    true,
			writable: role == noderole.RoleHub,
		}
	}

	g := &failoverGroup{
		t:            t,
		net:          newFaultNetwork(),
		rootFP:       ca.Fingerprint(),
		hub1:         makeHub("hub1", "10.0.0.1:8443", noderole.RoleHub),
		hub2:         makeHub("hub2", "10.0.0.2:8443", noderole.RoleHubRedundant),
		now:          now,
		cfg:          DefaultFailoverConfig(),
		writesByTerm: make(map[uint64]map[string]bool),
	}

	for i := 1; i <= agentCount; i++ {
		id := fmt.Sprintf("a%d", i)
		dir := t.TempDir()
		ns := noderole.NewStore(dir)
		if err := ns.Save(noderole.State{
			Role:        noderole.RoleAgent,
			Term:        1,
			ActiveHubID: "hub1",
		}); err != nil {
			t.Fatalf("save agent state: %v", err)
		}
		g.agents = append(g.agents, &simAgent{id: id, store: ns})
		g.agentIDs = append(g.agentIDs, id)
	}
	return g
}

func (g *failoverGroup) recordWrite(h *simHub) {
	if !h.alive || !h.writable {
		return
	}
	st := h.detector.Status(g.now)
	if st.Fenced {
		g.t.Fatalf("split-brain violation: fenced hub %s accepted write at term %d", h.id, st.Term)
	}
	if g.writesByTerm[st.Term] == nil {
		g.writesByTerm[st.Term] = make(map[string]bool)
	}
	g.writesByTerm[st.Term][h.id] = true
	if len(g.writesByTerm[st.Term]) > 1 {
		g.t.Fatalf("split-brain violation: multiple hubs accepted writes in term %d: %v", st.Term, g.writesByTerm[st.Term])
	}
}

func (g *failoverGroup) signAnnouncement(h *simHub) *pki.SignedHubAnnouncement {
	st := h.detector.Status(g.now)
	ann := pki.HubAnnouncement{
		Term:      st.Term,
		HubID:     h.id,
		Addresses: []string{h.addr},
	}
	signed, err := pki.SignHubAnnouncement(ann, h.key, h.chain)
	if err != nil {
		g.t.Fatalf("SignHubAnnouncement: %v", err)
	}
	g.historyAnns = append(g.historyAnns, signed)
	return signed
}

func (g *failoverGroup) step(d time.Duration) {
	g.now = g.now.Add(d)

	// Replication channel heartbeat between hub1 and hub2.
	if g.hub1.alive && g.hub2.alive && g.net.reachable(g.hub1.id, g.hub2.id) {
		g.hub2.detector.RecordChannelHeartbeat()
		t1 := g.hub1.detector.Status(g.now).Term
		t2 := g.hub2.detector.Status(g.now).Term
		if t1 > t2 {
			g.hub2.detector.RecordHigherTerm(t1)
			g.hub2.writable = false
		} else if t2 > t1 {
			g.hub1.detector.RecordHigherTerm(t2)
			g.hub1.writable = false
		}
	} else if g.hub2.alive {
		g.hub2.detector.RecordChannelFailure(g.now)
	}

	// Agents check reachability to hub1; if unreachable and hub2 is reachable, send report.
	for _, a := range g.agents {
		if g.hub1.alive && g.net.reachable(a.id, g.hub1.id) {
			continue
		}
		if g.hub2.alive && g.net.reachable(a.id, g.hub2.id) {
			st, _, _ := a.store.Load()
			g.net.send(a.id, g.hub2.id, "report", g.now, nil, st.Term)
		}
	}

	// Deliver due network messages.
	for _, env := range g.net.drainDue(g.now) {
		switch env.kind {
		case "report":
			if g.hub2.alive && env.to == g.hub2.id {
				g.hub2.detector.RecordAgentReport(env.from, env.term, g.now)
			}
		case "announce":
			if env.ann == nil {
				continue
			}
			ann, err := pki.VerifyHubAnnouncement(env.ann, g.rootFP, nil, g.now)
			if err != nil {
				continue
			}
			for _, a := range g.agents {
				if a.id == env.to {
					_, _ = a.store.ApplyHubAnnouncement(ann.Term, ann.HubID, ann.Addresses)
				}
			}
			if env.to == g.hub1.id && g.hub1.alive {
				if ann.Term > g.hub1.detector.Status(g.now).Term {
					g.hub1.detector.RecordHigherTerm(ann.Term)
					g.hub1.writable = false
				}
			}
			if env.to == g.hub2.id && g.hub2.alive {
				if ann.Term > g.hub2.detector.Status(g.now).Term {
					g.hub2.detector.RecordHigherTerm(ann.Term)
					g.hub2.writable = false
				}
			}
		}
	}

	// Evaluate Policy B on hub2 if it is alive and not yet active.
	if g.hub2.alive && !g.hub2.writable {
		dec := g.hub2.detector.Evaluate(g.now, g.agentIDs)
		if dec.Activated {
			g.hub2.writable = true
			signed := g.signAnnouncement(g.hub2)
			for _, a := range g.agents {
				g.net.send(g.hub2.id, a.id, "announce", g.now, signed, dec.NewTerm)
			}
			if g.hub1.alive {
				g.net.send(g.hub2.id, g.hub1.id, "announce", g.now, signed, dec.NewTerm)
			}
		}
	}

	g.recordWrite(g.hub1)
	g.recordWrite(g.hub2)
}

func saveHarnessState(dir string, st FailoverState) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "failover-state.json"), b, 0o600)
}

func loadHarnessState(dir string) (FailoverState, error) {
	b, err := os.ReadFile(filepath.Join(dir, "failover-state.json"))
	if err != nil {
		return FailoverState{}, err
	}
	var st FailoverState
	err = json.Unmarshal(b, &st)
	return st, err
}

func (g *failoverGroup) restartHub(h *simHub) {
	fs, err := loadHarnessState(h.dir)
	if err != nil {
		g.t.Fatalf("loadHarnessState(%s): %v", h.id, err)
	}
	h.detector = NewFailoverDetector(h.id, fs, g.cfg, func(next FailoverState) error {
		return saveHarnessState(h.dir, next)
	})
	h.alive = true
	h.writable = fs.ActiveHubID == h.id && fs.HigherTerm <= fs.Term
}

func (g *failoverGroup) assertConverged(wantHub string, wantTerm uint64) {
	g.t.Helper()
	for _, a := range g.agents {
		st, ok, err := a.store.Load()
		if err != nil || !ok {
			g.t.Fatalf("agent %s state load err=%v ok=%v", a.id, err, ok)
		}
		if st.Term != wantTerm || st.ActiveHubID != wantHub {
			g.t.Fatalf("agent %s not converged: got term=%d hub=%s, want term=%d hub=%s",
				a.id, st.Term, st.ActiveHubID, wantTerm, wantHub)
		}
	}
}

func TestFailoverHarnessScenarios(t *testing.T) {
	t.Run("active hub killed", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		g.hub1.alive = false
		g.hub1.writable = false
		for i := 0; i < 5; i++ {
			g.step(30 * time.Second)
		}
		if !g.hub2.writable || g.hub2.detector.Status(g.now).Term != 2 {
			t.Fatalf("expected hub2 active at term 2, got writable=%v state=%+v", g.hub2.writable, g.hub2.detector.Status(g.now))
		}
		g.assertConverged("hub2", 2)
	})

	t.Run("active hub isolated but alive gets fenced on heal", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		g.net.cutSymmetric("hub1", "hub2")
		for _, id := range g.agentIDs {
			g.net.cutSymmetric("hub1", id)
		}
		for i := 0; i < 4; i++ {
			g.step(30 * time.Second)
		}
		if !g.hub2.writable || g.hub2.detector.Status(g.now).Term != 2 {
			t.Fatalf("expected hub2 active at term 2")
		}
		// Heal network: hub1 learns of term 2 and is fenced immediately.
		g.net.healAll()
		g.step(1 * time.Second)
		if g.hub1.writable || !g.hub1.detector.Status(g.now).Fenced {
			t.Fatalf("expected hub1 fenced after heal, writable=%v status=%+v", g.hub1.writable, g.hub1.detector.Status(g.now))
		}
		g.assertConverged("hub2", 2)
	})

	t.Run("redundant hub isolated stays standby", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		g.net.cutSymmetric("hub2", "hub1")
		for _, id := range g.agentIDs {
			g.net.cutSymmetric("hub2", id)
		}
		for i := 0; i < 5; i++ {
			g.step(30 * time.Second)
		}
		if g.hub2.writable || g.hub2.detector.Status(g.now).Term != 1 {
			t.Fatalf("isolated hub2 must stay standby at term 1")
		}
	})

	t.Run("agents partitioned minority vs majority and tie", func(t *testing.T) {
		// 3 agents + hub2 = 4 voters; tie is 2 (hub2 + 1 agent).
		g := newFailoverGroup(t, 3)
		g.hub1.alive = false
		g.hub1.writable = false
		g.net.cutSymmetric("hub2", "a2")
		g.net.cutSymmetric("hub2", "a3")
		for i := 0; i < 4; i++ {
			g.step(30 * time.Second)
		}
		if g.hub2.writable || g.hub2.detector.Status(g.now).LastDecision.Reason != "tie" {
			t.Fatalf("expected tie standby, got writable=%v dec=%+v", g.hub2.writable, g.hub2.detector.Status(g.now).LastDecision)
		}
	})

	t.Run("messages delayed reordered and duplicated", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		for _, id := range g.agentIDs {
			g.net.setRule(id, "hub2", faultRule{delay: 500 * time.Millisecond, reorder: true, duplicate: true})
			g.net.setRule("hub2", id, faultRule{delay: 500 * time.Millisecond, reorder: true, duplicate: true})
		}
		g.hub1.alive = false
		g.hub1.writable = false
		for i := 0; i < 6; i++ {
			g.step(30 * time.Second)
		}
		if !g.hub2.writable || g.hub2.detector.Status(g.now).Term != 2 {
			t.Fatalf("expected hub2 active at term 2 under delayed/reordered/duplicated network")
		}
		g.assertConverged("hub2", 2)
	})

	t.Run("both hubs restarted preserves term and fenced state", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		g.net.cutSymmetric("hub1", "hub2")
		for _, id := range g.agentIDs {
			g.net.cutSymmetric("hub1", id)
		}
		for i := 0; i < 4; i++ {
			g.step(30 * time.Second)
		}
		g.net.healAll()
		g.step(1 * time.Second)
		if !g.hub1.detector.Status(g.now).Fenced {
			t.Fatalf("expected hub1 fenced before restart")
		}
		g.hub1.alive = false
		g.hub1.writable = false
		g.hub2.alive = false
		g.hub2.writable = false
		g.restartHub(g.hub1)
		g.restartHub(g.hub2)
		if !g.hub2.writable || g.hub2.detector.Status(g.now).Term != 2 {
			t.Fatalf("expected hub2 to remain active at term 2 after restart")
		}
		if g.hub1.writable || !g.hub1.detector.Status(g.now).Fenced {
			t.Fatalf("hub1 must remain fenced and not writable on restart")
		}
	})

	t.Run("stale announcement replayed is refused", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		stale := g.signAnnouncement(g.hub1) // term 1
		g.hub1.alive = false
		g.hub1.writable = false
		for i := 0; i < 5; i++ {
			g.step(30 * time.Second)
		}
		g.assertConverged("hub2", 2)
		// Replay stale term 1 announcement to all agents.
		for _, a := range g.agents {
			g.net.send("attacker", a.id, "announce", g.now, stale, 1)
		}
		g.step(1 * time.Second)
		g.assertConverged("hub2", 2)
	})
}
