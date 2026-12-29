package hub

import (
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/pki"
)

// This file is a SIMULATION of the failover components, for #1090. It is not the
// harness of decision 0108, section 8: it runs no hub and no agent, opens no
// connection and proves nothing about the behaviour of the product.
//
// What is real: FailoverDetector, noderole.Store and the signing and verifying
// of hub announcements. What the test does itself, in place of code that does
// not run here: it carries the messages, exchanges the terms of the two hubs
// (the only reason hub1 gets "fenced"), passes on a newer term from an agent to
// an old hub, applies announcements to the hubs' stores, decides what
// "writable" means and what a restarted hub may write. A green run means the
// components compose as the test drives them, not that a real group does.
//
// Not expressible here: the failback scenarios of decision 0110, section 7, and
// any difference between a clean stop and a crash in the middle of a write.

// simStep is the time one round of the simulation usually takes.
const simStep = 30 * time.Second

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
	seq   int
	// lastSeq is the newest send delivered on each link; reordered counts the
	// messages delivered after one sent later, duplicated the second copies.
	lastSeq    map[string]int
	delivered  map[int]bool
	reordered  int
	duplicated int
}

type netEnvelope struct {
	from      string
	to        string
	deliverAt time.Time
	kind      string
	ann       *pki.SignedHubAnnouncement
	term      uint64
	observed  string // the hub a report names
	seq       int    // send order
}

func newFaultNetwork() *faultNetwork {
	return &faultNetwork{
		rules:     make(map[string]faultRule),
		rng:       rand.New(rand.NewSource(42)),
		lastSeq:   make(map[string]int),
		delivered: make(map[int]bool),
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

func (n *faultNetwork) send(from, to, kind string, now time.Time, ann *pki.SignedHubAnnouncement, term uint64, observed ...string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	r := n.rules[linkKey(from, to)]
	if r.cut {
		return
	}
	deliverAt := now.Add(r.delay)
	if r.reorder {
		// Up to two whole steps late, so a later send can overtake this one.
		deliverAt = deliverAt.Add(time.Duration(n.rng.Intn(3)) * simStep)
	}
	n.seq++
	env := netEnvelope{from: from, to: to, deliverAt: deliverAt, kind: kind, ann: ann, term: term, seq: n.seq}
	if len(observed) > 0 {
		env.observed = observed[0]
	}
	n.queue = append(n.queue, env)
	if r.duplicate {
		dup := env
		dup.deliverAt = deliverAt.Add(simStep)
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
	// Messages arrive by delivery time, not by send order.
	slices.SortStableFunc(due, func(a, b netEnvelope) int { return a.deliverAt.Compare(b.deliverAt) })
	for _, e := range due {
		link := linkKey(e.from, e.to)
		switch {
		case n.delivered[e.seq]:
			n.duplicated++
		case e.seq < n.lastSeq[link]:
			n.reordered++
		}
		n.delivered[e.seq] = true
		n.lastSeq[link] = max(n.lastSeq[link], e.seq)
	}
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
	latest       *pki.SignedHubAnnouncement // of the last activation
	// isolatedWriterOK is set by a scenario in which the old hub cannot learn
	// of the new term: nothing stops it writing until it does.
	isolatedWriterOK bool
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

// checkWriters is the two-writers invariant of NODE-2, over both hubs at once.
// Two writers in one term are never allowed. Two writers in different terms are
// allowed only when the scenario says so and the hubs cannot reach each other.
func (g *failoverGroup) checkWriters() error {
	var writers []*simHub
	for _, h := range []*simHub{g.hub1, g.hub2} {
		if !h.alive || !h.writable {
			continue
		}
		st := h.detector.Status(g.now)
		if st.Fenced {
			return fmt.Errorf("fenced hub %s accepted a write at term %d", h.id, st.Term)
		}
		if g.writesByTerm[st.Term] == nil {
			g.writesByTerm[st.Term] = make(map[string]bool)
		}
		g.writesByTerm[st.Term][h.id] = true
		if len(g.writesByTerm[st.Term]) > 1 {
			return fmt.Errorf("multiple hubs accepted writes in term %d: %v", st.Term, g.writesByTerm[st.Term])
		}
		writers = append(writers, h)
	}
	if len(writers) < 2 {
		return nil
	}
	if !g.isolatedWriterOK || g.channelUp() {
		return fmt.Errorf("two writers at once: %s at term %d and %s at term %d",
			writers[0].id, writers[0].detector.Status(g.now).Term,
			writers[1].id, writers[1].detector.Status(g.now).Term)
	}
	return nil
}

func (g *failoverGroup) channelUp() bool {
	return g.net.reachable(g.hub1.id, g.hub2.id) && g.net.reachable(g.hub2.id, g.hub1.id)
}

// learn has h verify a signed announcement and take it, as the test's stand-in
// for a hub doing so: a higher term fences the detector and goes to the store.
func (g *failoverGroup) learn(h *simHub, signed *pki.SignedHubAnnouncement) {
	ann, err := pki.VerifyHubAnnouncement(signed, g.rootFP, nil, g.now)
	if err != nil {
		g.t.Fatalf("VerifyHubAnnouncement: %v", err)
	}
	if ann.Term > h.detector.Status(g.now).Term && ann.HubID != h.id {
		h.detector.RecordHigherTerm(ann.Term)
		h.writable = false
	}
	g.apply(h.store, ann)
}

// apply writes an announcement to a node's store; an old or repeated one is
// refused by the store, any other error fails the test.
func (g *failoverGroup) apply(store *noderole.Store, ann pki.HubAnnouncement) {
	_, err := store.ApplyHubAnnouncement(ann.Term, ann.HubID, ann.Addresses)
	if err != nil && !errors.Is(err, noderole.ErrStaleTerm) {
		g.t.Fatalf("ApplyHubAnnouncement: %v", err)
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
	return signed
}

// step advances the clock and runs one round. The order is the test's own: the
// hubs exchange terms before either counts as having written.
func (g *failoverGroup) step(d time.Duration) {
	g.now = g.now.Add(d)

	// Replication channel heartbeat, and the term exchange done by the test.
	if g.hub1.alive && g.hub2.alive && g.channelUp() {
		g.hub2.detector.RecordChannelHeartbeat()
		if g.latest != nil {
			g.learn(g.hub1, g.latest)
		}
	} else if g.hub2.alive {
		g.hub2.detector.RecordChannelFailure(g.now)
	}

	// An agent that can reach hub1 tells it a newer term it holds (decision
	// 0108, section 5); one that cannot, and can reach hub2, reports to hub2.
	for _, a := range g.agents {
		st, _, err := a.store.Load()
		if err != nil {
			g.t.Fatalf("agent %s: %v", a.id, err)
		}
		if g.hub1.alive && g.net.reachable(a.id, g.hub1.id) {
			if st.Term > g.hub1.detector.Status(g.now).Term {
				g.net.send(a.id, g.hub1.id, "newer-term", g.now, nil, st.Term)
			}
			continue
		}
		if g.hub2.alive && g.net.reachable(a.id, g.hub2.id) {
			g.net.send(a.id, g.hub2.id, "report", g.now, nil, st.Term, st.ActiveHubID)
		}
	}

	// Deliver due network messages.
	for _, env := range g.net.drainDue(g.now) {
		switch env.kind {
		case "report":
			if g.hub2.alive {
				g.hub2.detector.RecordAgentReport(env.from, env.observed, env.term, g.now)
			}
		case "newer-term":
			if g.hub1.alive {
				g.hub1.detector.RecordHigherTerm(env.term)
				g.hub1.writable = g.hub1.writable && !g.hub1.detector.Status(g.now).Fenced
			}
		case "announce":
			if env.to == g.hub1.id {
				if g.hub1.alive {
					g.learn(g.hub1, env.ann)
				}
				continue
			}
			ann, err := pki.VerifyHubAnnouncement(env.ann, g.rootFP, nil, g.now)
			if err != nil {
				g.t.Fatalf("VerifyHubAnnouncement: %v", err)
			}
			for _, a := range g.agents {
				if a.id == env.to {
					g.apply(a.store, ann)
				}
			}
		}
	}

	// Evaluate Policy B on hub2 if it is alive and not yet active.
	if g.hub2.alive && !g.hub2.writable {
		dec := g.hub2.detector.Evaluate(g.now, g.agentIDs)
		if dec.Activated {
			g.hub2.writable = true
			g.latest = g.signAnnouncement(g.hub2)
			g.learn(g.hub2, g.latest)
			for _, to := range append([]string{g.hub1.id}, g.agentIDs...) {
				g.net.send(g.hub2.id, to, "announce", g.now, g.latest, dec.NewTerm)
			}
		}
	}

	if err := g.checkWriters(); err != nil {
		g.t.Fatalf("split-brain violation: %v", err)
	}
}

func (g *failoverGroup) steps(n int) {
	for range n {
		g.step(simStep)
	}
}

func (g *failoverGroup) stopHub(h *simHub) { h.alive, h.writable = false, false }

func (g *failoverGroup) isolateHub1() {
	g.net.cutSymmetric("hub1", "hub2")
	for _, id := range g.agentIDs {
		g.net.cutSymmetric("hub1", id)
	}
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

// assertConverged checks that every agent and every running hub hold the same
// hub and term, and that no hub but that one writes or believes itself active.
// A fenced detector keeps its own old term and hub id; only its store, which the
// test wrote through learn, names the new ones.
func (g *failoverGroup) assertConverged(wantHub string, wantTerm uint64) {
	g.t.Helper()
	stores := make(map[string]*noderole.Store)
	for _, h := range []*simHub{g.hub1, g.hub2} {
		if h.alive { // a stopped hub cannot have heard anything
			stores[h.id] = h.store
		}
	}
	for _, a := range g.agents {
		stores[a.id] = a.store
	}
	for id, store := range stores {
		st, ok, err := store.Load()
		if err != nil || !ok {
			g.t.Fatalf("%s state load err=%v ok=%v", id, err, ok)
		}
		if st.Term != wantTerm || st.ActiveHubID != wantHub {
			g.t.Fatalf("%s not converged: got term=%d hub=%s, want term=%d hub=%s",
				id, st.Term, st.ActiveHubID, wantTerm, wantHub)
		}
	}
	for _, h := range []*simHub{g.hub1, g.hub2} {
		st := h.detector.Status(g.now)
		if h.id == wantHub {
			if !h.alive || !h.writable || st.Fenced || st.Term != wantTerm || st.ActiveHubID != wantHub {
				g.t.Fatalf("%s should be the active hub: writable=%v status=%+v", h.id, h.writable, st)
			}
		} else if h.writable || (h.alive && !st.Fenced && st.ActiveHubID == h.id) {
			g.t.Fatalf("%s should not be active: writable=%v status=%+v", h.id, h.writable, st)
		}
	}
}

func TestFailoverHarnessScenarios(t *testing.T) {
	t.Parallel()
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

	t.Run("two writers invariant trips across terms", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		g.isolatedWriterOK = true
		g.isolateHub1()
		g.steps(4) // hub1 at term 1 and hub2 at term 2 both write, cut apart
		g.isolatedWriterOK = false
		if g.checkWriters() == nil {
			t.Fatal("two writers in different terms must trip when not allowed")
		}
		g.isolatedWriterOK = true
		g.net.healAll()
		if g.checkWriters() == nil {
			t.Fatal("two writers in different terms must trip when the hubs can reach each other")
		}
	})

	t.Run("active hub isolated but alive gets fenced on heal", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		g.isolatedWriterOK = true
		g.isolateHub1()
		g.steps(4)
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
		old := g.signAnnouncement(g.hub1) // term 1
		for _, id := range g.agentIDs {
			// hub1's last announcement is held until after the failover.
			g.net.setRule("hub1", id, faultRule{delay: 8 * simStep})
			g.net.send("hub1", id, "announce", g.now, old, 1)
			g.net.setRule(id, "hub2", faultRule{reorder: true, duplicate: true})
			g.net.setRule("hub2", id, faultRule{delay: simStep, reorder: true, duplicate: true})
		}
		g.stopHub(g.hub1)
		g.steps(7)
		g.assertConverged("hub2", 2)
		g.steps(3) // the old announcement arrives now
		g.assertConverged("hub2", 2)
		if g.net.reordered == 0 || g.net.duplicated == 0 {
			t.Fatalf("faults not exercised: reordered=%d duplicated=%d", g.net.reordered, g.net.duplicated)
		}
	})

	t.Run("both hubs restarted preserves term and fenced state", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		g.isolatedWriterOK = true
		g.isolateHub1()
		g.steps(4)
		g.net.healAll()
		g.step(time.Second)
		if !g.hub1.detector.Status(g.now).Fenced {
			t.Fatalf("expected hub1 fenced before restart")
		}
		g.stopHub(g.hub1)
		g.stopHub(g.hub2)
		g.restartHub(g.hub1)
		g.restartHub(g.hub2)
		// Before any exchange: only the saved files speak.
		g.assertConverged("hub2", 2)
	})

	t.Run("repeated short outages never activate", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		for range 5 {
			g.isolateHub1()
			g.steps(3) // 60 s after the first failure: under outage time + window
			g.net.healAll()
			g.steps(1)
		}
		if g.hub2.writable || g.latest != nil {
			t.Fatalf("hub2 activated on flapping links: %+v", g.hub2.detector.Status(g.now))
		}
		g.assertConverged("hub1", 1)
	})

	t.Run("repeated flapping after failover keeps one term", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		g.isolatedWriterOK = true
		g.isolateHub1()
		g.steps(4)
		for range 5 {
			g.net.healAll()
			g.steps(1)
			g.assertConverged("hub2", 2)
			g.isolateHub1()
			g.steps(12) // past the hold-down
			g.assertConverged("hub2", 2)
		}
	})

	// The old hub was down, not told of the new term, and comes back.
	t.Run("old hub returns after an outage", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		g.stopHub(g.hub1)
		g.steps(12)
		g.restartHub(g.hub1) // the test lets it write until it hears otherwise
		g.step(time.Second)
		g.assertConverged("hub2", 2)
	})

	t.Run("old hub returns cut from the new hub and learns from agents", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		g.stopHub(g.hub1)
		g.steps(5) // the announcement sent to the stopped hub1 is lost
		g.net.cutSymmetric("hub1", "hub2")
		g.restartHub(g.hub1)
		g.step(time.Second)
		// Fenced by the agents' term; no announcement reached its store yet.
		if g.hub1.writable || !g.hub1.detector.Status(g.now).Fenced {
			t.Fatalf("hub1 not fenced by the agents' newer term")
		}
		g.net.healAll()
		g.step(time.Second)
		g.assertConverged("hub2", 2)
	})

	t.Run("old hub returns with no way to learn the term", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		g.stopHub(g.hub1)
		g.steps(5) // the announcement sent to the stopped hub1 is lost
		g.isolatedWriterOK = true
		g.isolateHub1()
		g.restartHub(g.hub1)
		g.steps(12)
		// A limit of the components, not a guarantee: it still writes at term 1.
		if !g.hub1.writable || g.hub1.detector.Status(g.now).Fenced {
			t.Fatalf("nothing told hub1 of term 2, got %+v", g.hub1.detector.Status(g.now))
		}
		g.net.healAll()
		g.step(time.Second)
		g.assertConverged("hub2", 2)
	})

	t.Run("old hub returns with restored old state", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		backup, err := loadHarnessState(g.hub1.dir)
		if err != nil {
			t.Fatal(err)
		}
		g.isolatedWriterOK = true
		g.isolateHub1()
		g.steps(4)
		g.net.healAll()
		g.step(time.Second)
		g.assertConverged("hub2", 2)

		g.stopHub(g.hub1)
		if err := saveHarnessState(g.hub1.dir, backup); err != nil {
			t.Fatal(err)
		}
		g.isolateHub1()
		g.restartHub(g.hub1)
		g.step(time.Second)
		// The restored file holds no fence: it is lost until hub1 hears again.
		if !g.hub1.writable || g.hub1.detector.Status(g.now).Fenced {
			t.Fatalf("restored state unexpectedly fenced: %+v", g.hub1.detector.Status(g.now))
		}
		g.net.healAll()
		g.step(time.Second)
		g.assertConverged("hub2", 2)
	})

	t.Run("stale announcement replayed is refused", func(t *testing.T) {
		g := newFailoverGroup(t, 3)
		stale := g.signAnnouncement(g.hub1) // term 1
		g.stopHub(g.hub1)
		g.steps(5)
		g.assertConverged("hub2", 2)
		// Replay stale term 1 announcement to all agents.
		for _, a := range g.agents {
			g.net.send("attacker", a.id, "announce", g.now, stale, 1)
		}
		g.step(time.Second)
		g.assertConverged("hub2", 2)
	})
}
