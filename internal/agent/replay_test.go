package agent

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// countingCollector numbers its reports in uptime_seconds and stamps them
// with the time.
type countingCollector struct{ n atomic.Uint64 }

func (c *countingCollector) Collect(context.Context) (*agentv1.MetricsReport, error) {
	return &agentv1.MetricsReport{
		CollectedAt:   timestamppb.Now(),
		UptimeSeconds: c.n.Add(1),
		PhysicalDisks: []*agentv1.PhysicalDisk{{Device: "sda", Serial: "x"}},
	}, nil
}

func report(at time.Time, n uint64) *agentv1.MetricsReport {
	return &agentv1.MetricsReport{CollectedAt: timestamppb.New(at), UptimeSeconds: n}
}

func uptimes(rs []*agentv1.MetricsReport) []uint64 {
	var out []uint64
	for _, r := range rs {
		out = append(out, r.GetUptimeSeconds())
	}
	return out
}

func TestReplayRingIsBoundedAndKeepsTheOldestFirst(t *testing.T) {
	now := time.Now()
	q := replayRing{max: 3}
	for i := range 5 {
		q.push(report(now.Add(time.Duration(i)*time.Second), uint64(i)), false, now)
	}
	got := uptimes(q.take(time.Hour, now))
	if len(got) != 3 || got[0] != 2 || got[2] != 4 {
		t.Fatalf("ring = %v, want the newest three, oldest first", got)
	}
	if q.len() != 0 {
		t.Errorf("take left %d", q.len())
	}

	// The bytes bound: a few big reports push the oldest out.
	q = replayRing{max: 1000}
	big := make([]*agentv1.DiskMetrics, 2000)
	for i := range big {
		big[i] = &agentv1.DiskMetrics{MountPoint: "/a/rather/long/mount/point/for/the/size", Filesystem: "ext4", TotalBytes: 1 << 40, UsedBytes: 1 << 39}
	}
	for i := range 20 {
		r := report(now, uint64(i))
		r.Disks = big
		q.push(r, false, now)
	}
	if q.bytes > replayRingBytes || q.len() == 0 || q.len() == 20 {
		t.Errorf("bytes %d (bound %d), %d reports", q.bytes, replayRingBytes, q.len())
	}
}

func TestReplayRingDropsOldSentReportsAndTheWindow(t *testing.T) {
	now := time.Now()
	q := replayRing{max: 100}
	q.push(report(now.Add(-2*time.Hour), 1), false, now)    // beyond the window
	q.push(report(now.Add(-10*time.Minute), 2), true, now)  // sent, too long ago
	q.push(report(now.Add(-10*time.Minute), 3), false, now) // collected offline
	q.push(report(now.Add(-time.Minute), 4), true, now)     // sent, recent
	r := report(now, 5)
	r.PhysicalDisks = []*agentv1.PhysicalDisk{{Device: "sda"}}
	q.push(r, false, now)
	if r.PhysicalDisks != nil {
		t.Error("the physical disks were kept")
	}
	got := uptimes(q.take(time.Hour, now))
	if want := []uint64{3, 4, 5}; len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("taken = %v, want %v", got, want)
	}

	// What was not sent goes back before what came meanwhile, not flagged.
	back := []*agentv1.MetricsReport{report(now, 6), report(now, 7)}
	back[0].Replayed = true
	q.push(report(now, 8), false, now)
	q.putBack(back, now)
	got = uptimes(q.take(time.Hour, now))
	if len(got) != 3 || got[0] != 6 || got[2] != 8 || back[0].Replayed {
		t.Errorf("after putBack = %v (replayed flag %v)", got, back[0].Replayed)
	}
}

// replayHub answers the first connection with Welcome (offering window), lets
// the agent send a few live reports and ends the stream; it answers the next
// connection only after a pause (the hub is away), then hands every metrics
// report of that connection to got.
func replayHub(t *testing.T, window time.Duration, pause time.Duration, got chan<- *agentv1.MetricsReport) *grpc.ClientConn {
	t.Helper()
	return newFakeHub(t, func(n int, s stream) error {
		if _, err := s.Recv(); err != nil {
			return err
		}
		w := welcome("a", time.Hour, 10*time.Millisecond)
		if window > 0 {
			w.GetWelcome().ReplayWindow = durationpb.New(window)
		}
		if n == 1 {
			if err := s.Send(w); err != nil {
				return err
			}
			for live := 0; live < 3; {
				msg, err := s.Recv()
				if err != nil {
					return err
				}
				if msg.GetMetrics() != nil {
					live++
				}
			}
			return nil // the hub goes away
		}
		if n > 2 {
			<-s.Context().Done()
			return nil
		}
		time.Sleep(pause)
		if err := s.Send(w); err != nil {
			return err
		}
		for {
			msg, err := s.Recv()
			if err != nil {
				return err
			}
			if m := msg.GetMetrics(); m != nil {
				select {
				case got <- m:
				case <-s.Context().Done():
					return nil
				}
			}
		}
	})
}

// After the hub was away the agent sends what it collected meanwhile, and the
// reports it had sent just before, oldest first and flagged, then live ones.
func TestAgentReplaysTheReportsOfAnOutage(t *testing.T) {
	got := make(chan *agentv1.MetricsReport, 1000)
	conn := replayHub(t, time.Hour, 300*time.Millisecond, got)
	o := opts()
	c := &countingCollector{}
	o.Collector = c
	runAgent(t, conn, o)

	// Replayed and live reports come side by side; read until the replay
	// has been over for a while.
	var replayed []*agentv1.MetricsReport
	live := 0
	deadline := time.After(10 * time.Second)
	for quiet := 0; quiet < 20; {
		select {
		case m := <-got:
			if m.GetReplayed() {
				replayed = append(replayed, m)
				quiet = 0
			} else {
				live++
				quiet++
			}
		case <-deadline:
			t.Fatalf("still replaying after 10 s: %d replayed, %d live", len(replayed), live)
		}
	}
	if len(replayed) < 10 {
		t.Fatalf("replayed %d reports over a 300 ms outage at 10 ms", len(replayed))
	}
	ups := uptimes(replayed)
	for i := 1; i < len(ups); i++ {
		if ups[i] <= ups[i-1] {
			t.Fatalf("not oldest first: %v", ups)
		}
	}
	// The reports of the first session come again: the hub may have lost them.
	if ups[0] > 3 {
		t.Errorf("the first replayed report is %d; the ones sent before the outage are missing", ups[0])
	}
	for _, r := range replayed {
		if r.GetPhysicalDisks() != nil {
			t.Fatal("a replayed report carries the physical disks")
		}
	}
}

// A hub that does not offer a window (an older hub, or the history off) gets
// no replayed report, and the agent does not collect while it is away.
func TestAgentDoesNotReplayToAHubWithoutAWindow(t *testing.T) {
	got := make(chan *agentv1.MetricsReport, 1000)
	conn := replayHub(t, 0, 300*time.Millisecond, got)
	o := opts()
	c := &countingCollector{}
	o.Collector = c
	runAgent(t, conn, o)

	for i := range 5 {
		select {
		case m := <-got:
			if m.GetReplayed() {
				t.Fatalf("report %d was replayed to a hub that does not take them", i)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no live report")
		}
	}
	// Collections: 3 or so live in the first session, none during the 300 ms
	// pause, a few live in the second.
	if n := c.n.Load(); n > 20 {
		t.Errorf("%d collections: the agent collected while the hub was away", n)
	}
}

func TestReplayWindowFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if got := loadReplayWindow(dir); got != 0 {
		t.Fatalf("empty directory: window = %v", got)
	}
	if err := saveReplayWindow(dir, time.Hour); err != nil {
		t.Fatal(err)
	}
	if got := loadReplayWindow(dir); got != time.Hour {
		t.Fatalf("window = %v, want 1h", got)
	}
	// An offer of none removes it; removing what is not there is not an error.
	if err := saveReplayWindow(dir, 0); err != nil {
		t.Fatal(err)
	}
	if got := loadReplayWindow(dir); got != 0 {
		t.Fatalf("after 0: window = %v", got)
	}
	if err := saveReplayWindow(dir, 0); err != nil {
		t.Fatalf("removing a missing file: %v", err)
	}
	// No directory, nothing kept and nothing read.
	if err := saveReplayWindow("", time.Hour); err != nil || loadReplayWindow("") != 0 {
		t.Fatal("an empty directory must keep nothing")
	}
}

// A damaged or foreign file never gives a window (UPD-4).
func TestReplayWindowFileIgnoresWhatItCannotUse(t *testing.T) {
	for _, body := range []string{"", "soon\n", "-5m\n", "0s\n", "1000000h\n", "\x00\x01"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, replayWindowFile), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := loadReplayWindow(dir); got != 0 {
			t.Errorf("%q: window = %v, want none", body, got)
		}
	}
}

// An agent restarted while its hub is away (it never met the hub since it
// started) keeps collecting, because it remembers the window the hub offered,
// and replays what it collected when the hub is back (#934).
func TestAgentRestartedDuringAnOutageReplaysWhatItCollected(t *testing.T) {
	dir := t.TempDir()

	// First life: meets a hub that offers a window, then stops.
	got := make(chan *agentv1.MetricsReport, 1000)
	conn := replayHub(t, time.Hour, 50*time.Millisecond, got)
	o := opts()
	o.Collector = &countingCollector{}
	o.StateDir = dir
	stop, done := runAgent(t, conn, o)
	for range 3 {
		select {
		case <-got:
		case <-time.After(10 * time.Second):
			t.Fatal("no report in the first life")
		}
	}
	stop()
	if err := <-done; err != nil {
		t.Fatalf("Run after cancel = %v, want nil", err)
	}
	if loadReplayWindow(dir) != time.Hour {
		t.Fatal("the window offered by the hub was not kept")
	}

	// Second life: the hub is away for a while (its Welcome is late), and
	// the agent has not met it since it started.
	got2 := make(chan *agentv1.MetricsReport, 1000)
	conn2 := newFakeHub(t, func(n int, s stream) error {
		if _, err := s.Recv(); err != nil {
			return err
		}
		if n == 1 {
			time.Sleep(1500 * time.Millisecond) // the agent looks every second
		}
		w := welcome("a", time.Hour, 10*time.Millisecond)
		w.GetWelcome().ReplayWindow = durationpb.New(time.Hour)
		if err := s.Send(w); err != nil {
			return err
		}
		for {
			msg, err := s.Recv()
			if err != nil {
				return err
			}
			if m := msg.GetMetrics(); m != nil {
				select {
				case got2 <- m:
				case <-s.Context().Done():
					return nil
				}
			}
		}
	})
	c2 := &countingCollector{}
	o2 := opts()
	o2.Collector = c2
	o2.StateDir = dir
	runAgent(t, conn2, o2)

	// The interval of the hub is not known to a new process, so the agent
	// collects at the default one: the 1.5 s of the outage give at least one
	// report, which must come flagged as replayed.
	deadline := time.After(10 * time.Second)
	for {
		select {
		case m := <-got2:
			if m.GetReplayed() {
				if c2.n.Load() == 0 {
					t.Fatal("a replayed report without a collection")
				}
				return
			}
		case <-deadline:
			t.Fatal("no replayed report after a restart during an outage: the kept window was not used")
		}
	}
}

// Without a kept window the agent restarted during an outage collects nothing
// (the behaviour before #934), and a hub that offers none removes the file.
func TestAgentWithoutAKeptWindowCollectsNothingAndAHubWithoutOneClearsIt(t *testing.T) {
	dir := t.TempDir()
	c := &countingCollector{}
	conn := newFakeHub(t, func(n int, s stream) error {
		if _, err := s.Recv(); err != nil {
			return err
		}
		time.Sleep(300 * time.Millisecond) // the hub is away
		if err := s.Send(welcome("a", time.Hour, 10*time.Millisecond)); err != nil {
			return err
		}
		<-s.Context().Done()
		return nil
	})
	o := opts()
	o.Collector = c
	o.StateDir = dir
	runAgent(t, conn, o)
	time.Sleep(200 * time.Millisecond)
	if n := c.n.Load(); n != 0 {
		t.Fatalf("%d collections while the hub was away with no window kept", n)
	}

	// A file left by an earlier hub is removed when this one offers no window.
	if err := saveReplayWindow(dir, time.Hour); err != nil {
		t.Fatal(err)
	}
	conn2 := newFakeHub(t, func(n int, s stream) error {
		if _, err := s.Recv(); err != nil {
			return err
		}
		if err := s.Send(welcome("a", time.Hour, 10*time.Millisecond)); err != nil {
			return err
		}
		<-s.Context().Done()
		return nil
	})
	o2 := opts()
	o2.StateDir = dir
	runAgent(t, conn2, o2)
	deadline := time.Now().Add(10 * time.Second)
	for loadReplayWindow(dir) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the kept window stayed after a hub offered none")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
