package hub

import (
	"context"
	"math"
	"net"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/CodexCircle/Regulus/internal/agent"
	"github.com/CodexCircle/Regulus/internal/config"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// #334: an outage of fifteen minutes (here the agent's connection; the hub
// kept running and made the 15-minute window without those minutes). The
// replay fills every minute, a minute that has live reports keeps them, and
// the window that was made already is made again.
func TestHistoryReplayFillsAnOutageWithoutAGap(t *testing.T) {
	t.Parallel()
	m, clock := testHistory(t, 72*time.Hour, 90*24*time.Hour)
	ctx := context.Background()
	at := func(min int, sec int) time.Time {
		return historyT0.Add(time.Duration(min)*time.Minute + time.Duration(sec)*time.Second)
	}
	flushAt := func(tm time.Time) {
		t.Helper()
		*clock = tm
		if err := m.flush(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 5 { // live: minutes 0 to 4
		m.record("a", at(i, 5), pt(10, 500))
		flushAt(at(i+1, 1))
	}
	flushAt(at(20, 1)) // the outage: the window 10:00 is made of 5 minutes
	if q := rows(t, m, "a", 15)[historyT0.Unix()]; q.samples != 5 {
		t.Fatalf("the window before the replay holds %d reports", q.samples)
	}
	*clock = at(20, 2)
	m.recordReplay("a", at(3, 30), pt(99, 900)) // a minute that has live reports
	for i := 5; i < 20; i++ {
		m.recordReplay("a", at(i, 5), pt(50, 500))
	}
	m.record("a", at(20, 5), pt(10, 500)) // live again
	flushAt(at(21, 15))

	minutes := rows(t, m, "a", 1)
	for i := range 21 {
		r, ok := minutes[at(i, 0).Unix()]
		if !ok {
			t.Fatalf("minute %d is missing: a gap", i)
		}
		if i == 3 && (r.cpu == nil || *r.cpu != 10 || r.samples != 1) {
			t.Errorf("the live minute 3 was replaced: cpu %v, %d reports", *r.cpu, r.samples)
		}
	}
	q := rows(t, m, "a", 15)[historyT0.Unix()]
	// 5 live minutes at 10 and 10 replayed at 50: (50+500)/15.
	if q.samples != 15 || q.cpu == nil || math.Abs(*q.cpu-550.0/15) > 1e-9 {
		t.Errorf("the window after the replay: %d reports, cpu %v", q.samples, q.cpu)
	}

	// Sending the same minutes again changes nothing.
	*clock = at(22, 0)
	m.recordReplay("a", at(6, 5), pt(0, 1))
	flushAt(at(22, 30))
	if r := rows(t, m, "a", 1)[at(6, 0).Unix()]; r.cpu == nil || *r.cpu != 50 {
		t.Errorf("a second replay replaced minute 6: %v", r.cpu)
	}
	flushAt(at(31, 0))
	if q := rows(t, m, "a", 15)[at(15, 0).Unix()]; q.samples != 6 {
		t.Errorf("window 10:15 holds %d reports, want 6", q.samples)
	}
}

// A live and a replayed bucket of one minute written in one batch: the live
// one is kept, whichever completed first.
func TestHistoryLiveMinuteWinsOverAReplayInOneBatch(t *testing.T) {
	t.Parallel()
	m, clock := testHistory(t, 72*time.Hour, 0)
	*clock = historyT0.Add(5 * time.Minute)
	m.recordReplay("a", historyT0.Add(5*time.Second), pt(99, 1))
	m.recordReplay("a", historyT0.Add(65*time.Second), pt(99, 1)) // completes the first
	m.record("a", historyT0.Add(10*time.Second), pt(1, 1))
	*clock = historyT0.Add(5*time.Minute + 20*time.Second)
	if err := m.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := rows(t, m, "a", 1)
	if got := r[historyT0.Unix()]; got.cpu == nil || *got.cpu != 1 {
		t.Errorf("minute 0 has cpu %v, want the live 1", got.cpu)
	}
	if got := r[historyT0.Unix()+60]; got.cpu == nil || *got.cpu != 99 {
		t.Errorf("minute 1 has cpu %v, want the replayed 99", got.cpu)
	}
}

// A minute of replayed reports stays open while they keep coming, so a flush
// in the middle of a burst does not split it.
func TestHistoryReplayMinuteWaitsForTheBurst(t *testing.T) {
	t.Parallel()
	m, clock := testHistory(t, 72*time.Hour, 0)
	*clock = historyT0.Add(10 * time.Minute)
	m.recordReplay("a", historyT0.Add(5*time.Second), pt(10, 1))
	*clock = historyT0.Add(10*time.Minute + 5*time.Second)
	if err := m.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	m.recordReplay("a", historyT0.Add(15*time.Second), pt(30, 1))
	*clock = historyT0.Add(11 * time.Minute)
	if err := m.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := rows(t, m, "a", 1)[historyT0.Unix()]; r.samples != 2 || *r.cpu != 20 {
		t.Errorf("minute 0: %d reports, cpu %v", r.samples, *r.cpu)
	}
}

func TestReplayLimitsOfASession(t *testing.T) {
	t.Parallel()
	now := time.Now()
	sess := &session{}
	n := 0
	for sess.allowReplay(now) {
		n++
	}
	if n != replayBurst {
		t.Fatalf("burst = %d", n)
	}
	if !sess.allowReplay(now.Add(time.Second)) {
		t.Error("no token after a second")
	}
	sess = &session{replayCount: replayMaxPerSession}
	if sess.allowReplay(now) {
		t.Error("allowed past the count of a session")
	}
	// The agent's ring always fits.
	if agent.DefaultReplayRing > replayMaxPerSession {
		t.Errorf("ring %d > hub limit %d", agent.DefaultReplayRing, replayMaxPerSession)
	}
}

func TestReplayTimeChecksAndCorrectsTheClock(t *testing.T) {
	t.Parallel()
	now := time.Now()
	sess := &session{liveFrom: now.Unix() / 60 * 60}
	sess.noteClock(&agentv1.Heartbeat{SentAt: timestamppb.New(now.Add(-10 * time.Minute))}, now)
	r := func(at time.Time) *agentv1.MetricsReport {
		return &agentv1.MetricsReport{CollectedAt: timestamppb.New(at)}
	}
	// The agent's clock is ten minutes behind: its 30 minutes ago is 20.
	got, ok := sess.replayTime(r(now.Add(-30*time.Minute)), now)
	if !ok || got.Sub(now.Add(-20*time.Minute)).Abs() > time.Second {
		t.Errorf("corrected = %v (%v), want 20 minutes ago", now.Sub(got), ok)
	}
	for name, at := range map[string]time.Time{
		"in the future":        now.Add(20 * time.Minute),
		"of the live minute":   now.Add(-10 * time.Minute),
		"beyond the window":    now.Add(-2 * time.Hour),
		"without collected_at": {},
	} {
		rep := r(at)
		if at.IsZero() {
			rep.CollectedAt = nil
		}
		if _, ok := sess.replayTime(rep, now); ok {
			t.Errorf("a report %s was accepted", name)
		}
	}
}

// The hub offers a window only while it stores a history, and takes replayed
// reports into that history only: not as the server's state, not in the hour
// in memory, and without the rate limit of the live reports.
func TestHubTakesReplayedReportsIntoTheHistoryOnly(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	stream, welcome := register(t, h, "r1")
	if welcome.GetReplayWindow().AsDuration() != replayWindow {
		t.Fatalf("replay window = %v", welcome.GetReplayWindow())
	}
	now := time.Now()
	if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Heartbeat{Heartbeat: &agentv1.Heartbeat{SentAt: timestamppb.New(now)}}}); err != nil {
		t.Fatal(err)
	}
	base := now.Add(-30 * time.Minute)
	for i := range 30 { // far faster than the live interval
		rep := &agentv1.MetricsReport{CollectedAt: timestamppb.New(base.Add(time.Duration(i) * 10 * time.Second)), Replayed: true,
			Cpu: &agentv1.CpuMetrics{UsagePercent: 50}}
		if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Metrics{Metrics: rep}}); err != nil {
			t.Fatal(err)
		}
	}
	count := func() (n int) {
		h.history.mu.Lock()
		defer h.history.mu.Unlock()
		for _, b := range h.history.pending {
			if b.agent == "r1" && b.replay {
				n += b.n
			}
		}
		if b := h.history.replayOpen["r1"]; b != nil {
			n += b.n
		}
		return n
	}
	waitFor(t, "30 replayed reports in the history", func() bool { return count() == 30 })
	waitFor(t, "30 accepted replays counted", func() bool { return h.stats.reportsReplayed.Load() == 30 })
	if s, _ := h.agents.metricsHistory("r1"); len(s) != 0 {
		t.Errorf("%d replayed reports in the hour in memory", len(s))
	}
	for _, info := range h.agents.agents() {
		if info.ID == "r1" && info.LastMetrics != nil {
			t.Error("a replayed report became the server's state")
		}
	}
}

func TestHubWithoutHistoryOffersNoReplay(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.BuiltinAgent = false
	cfg.MetricsRetention1m, cfg.MetricsRetention15m = 0, 0
	h := startHubWithConfig(t, cfg, WithVersion("1.2.3"))
	stream, welcome := register(t, h, "r2")
	if welcome.GetReplayWindow() != nil {
		t.Errorf("replay window = %v with the history off", welcome.GetReplayWindow())
	}
	if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Metrics{Metrics: &agentv1.MetricsReport{
		CollectedAt: timestamppb.New(time.Now().Add(-5 * time.Minute)), Replayed: true, Cpu: &agentv1.CpuMetrics{UsagePercent: 40},
	}}}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the replay dropped counter", func() bool { return h.stats.reportsReplayDropped.Load() == 1 })
}

// pastCollector stamps its reports with a clock that starts 45 minutes ago and
// moves 10 s per report, so that a test of a second shows minutes of history.
type pastCollector struct {
	start time.Time
	n     atomic.Int64
}

func (c *pastCollector) Collect(context.Context) (*agentv1.MetricsReport, error) {
	i := c.n.Add(1)
	return &agentv1.MetricsReport{
		CollectedAt: timestamppb.New(c.start.Add(time.Duration(i) * 10 * time.Second)),
		Cpu:         &agentv1.CpuMetrics{UsagePercent: 20},
		Memory:      &agentv1.MemoryMetrics{TotalBytes: 1000, UsedBytes: 400},
	}, nil
}

// serveHub runs a hub on cfg (whose database is already chosen) and returns a
// stop function that ends it; the test ends it too.
func serveHub(t *testing.T, cfg config.Config) (*Hub, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	h, err := New(ctx, cfg, quiet(), fstest.MapFS{}, WithVersion("9.9.9"), WithAgentIntervals(50*time.Millisecond, 50*time.Millisecond))
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- h.Serve(ctx, ln) }()
	var stopped atomic.Bool
	stop := func() {
		if stopped.Swap(true) {
			return
		}
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Serve returned %v", err)
		}
		_ = h.Close()
	}
	t.Cleanup(stop)
	return h, stop
}

// #334, end to end: a remote agent loses its hub, which stops; the agent keeps
// collecting; a hub starts again on the same data and address; the agent
// sends what it kept, and the stored history has every minute of the outage.
func TestAgentReplayFillsTheHistoryAfterTheHubWasAway(t *testing.T) {
	t.Parallel()
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.BuiltinAgent = false
	cfg.AgentListen = "127.0.0.1:" + strconv.Itoa(freePort(t))
	cfg.Updates.Check = false
	useTestDatabase(t, &cfg)
	h1, stop1 := serveHub(t, cfg)
	waitFor(t, "the agent listener", func() bool { return h1.AgentAddr() != "" })
	creds := enrollNew(t, h1, "outage")

	conn, err := creds.Dial(h1.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	col := &pastCollector{start: time.Now().Add(-45 * time.Minute)}
	go func() {
		_ = agent.Run(ctx, conn, agent.Options{
			Version: "9.9.9", ID: creds.AgentID, Log: quiet(), Collector: col,
			MinBackoff: 20 * time.Millisecond, MaxBackoff: 50 * time.Millisecond,
		})
		_ = conn.Close()
	}()
	waitFor(t, "live reports", func() bool { return col.n.Load() >= 5 })
	stop1()
	outageFrom := col.n.Load()
	// About 40 reports collected while no hub is there: close to seven
	// minutes of the agent's clock.
	waitFor(t, "reports collected during the outage", func() bool { return col.n.Load() >= outageFrom+40 })
	outageTo := col.n.Load()

	h2, _ := serveHub(t, cfg)
	waitFor(t, "the replay", func() bool {
		h2.history.mu.Lock()
		defer h2.history.mu.Unlock()
		b := h2.history.replayOpen[creds.AgentID]
		return b != nil && b.start >= col.start.Add(time.Duration(outageTo)*10*time.Second).Unix()/60*60
	})
	h2.history.now = func() time.Time { return time.Now().Add(time.Minute) }
	if err := h2.history.flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	stored := rows(t, h2.history, creds.AgentID, 1)
	first := col.start.Add(time.Duration(outageFrom+1)*10*time.Second).Unix() / 60 * 60
	last := col.start.Add(time.Duration(outageTo)*10*time.Second).Unix() / 60 * 60
	if last-first < 5*60 {
		t.Fatalf("the outage covers only %d s of the agent's clock", last-first)
	}
	for start := first; start <= last; start += 60 {
		if r, ok := stored[start]; !ok || r.samples == 0 {
			t.Fatalf("minute %s of the outage is missing (%d minutes stored)", time.Unix(start, 0).UTC().Format(time.TimeOnly), len(stored))
		}
	}
}
