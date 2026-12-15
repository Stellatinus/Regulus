package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// Replay of the reports collected while the hub was away (#334,
// docs/metrics.md "Replay after an outage"). When the hub's Welcome carries a
// replay window, the agent keeps a small ring of reports:
//
//   - those it collects while it has no session (collectOffline), at the
//     metrics interval the hub last asked for;
//   - those it sent in the last few minutes (replayRecent): a hub that stops
//     loses the minute it was filling and the one it had not written yet, and
//     what the agent sends into a dead connection before keepalive notices is
//     lost as well. The hub keeps a minute it already has, so sending these
//     again costs little.
//
// On the next session with a hub that offers a window, the ring is sent
// again, oldest first, flagged as replayed, at most one report every
// replayGap, beside the live reports. A hub that offers no window (an older
// hub, or one with the stored history off) gets nothing, and the ring is
// emptied and no longer filled.
//
// The window the last hub offered is kept in the agent's data directory
// (replayWindowFile, #934): an agent restarted while its hub is away has not
// met a hub yet, and without it would not know that it may keep reports, so it
// would collect nothing until the hub came back. What is kept is only the
// permission to collect; the ring is not written to disk, and a report is
// still sent only to a hub whose own Welcome offers a window.

const (
	// DefaultReplayRing is how many reports the ring holds: one hour at the
	// default interval of 10 s.
	DefaultReplayRing = 360
	// replayRingBytes bounds the ring by the encoded size of its reports, so
	// that a machine with many disks and interfaces does not keep megabytes.
	replayRingBytes = 512 << 10
	// replayRecent is how long a report that was sent stays in the ring.
	replayRecent = 3 * time.Minute
	// replayGap is the least time between two replayed reports (50 a second,
	// half of what the hub allows).
	replayGap = 20 * time.Millisecond
)

// replayWindowFile is where the agent keeps the replay window the last hub
// offered, in its data directory: one line, a duration such as "1h0m0s". A
// missing, unreadable or invalid file means "no window known" (UPD-4: an old
// or damaged file never stops the agent).
const replayWindowFile = "replay-window"

// maxKeptReplayWindow bounds what is believed from the file: the hub offers an
// hour, and a value far beyond that is a damaged file, not an offer.
const maxKeptReplayWindow = 24 * time.Hour

// loadReplayWindow reads the window kept in dir; 0 when there is none or the
// file cannot be used.
func loadReplayWindow(dir string) time.Duration {
	if dir == "" {
		return 0
	}
	b, err := os.ReadFile(filepath.Join(dir, replayWindowFile))
	if err != nil {
		return 0
	}
	d, err := time.ParseDuration(strings.TrimSpace(string(b)))
	if err != nil || d <= 0 || d > maxKeptReplayWindow {
		return 0
	}
	return d
}

// saveReplayWindow keeps window in dir, written whole or not at all; a window
// of 0 removes the file, because the last hub offered none.
func saveReplayWindow(dir string, window time.Duration) error {
	if dir == "" {
		return nil
	}
	if window <= 0 {
		err := os.Remove(filepath.Join(dir, replayWindowFile))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return writeAtomic(dir, replayWindowFile, []byte(window.String()+"\n"), 0o600)
}

type replayEntry struct {
	report *agentv1.MetricsReport
	at     time.Time // collected
	sent   bool
	size   int
}

// replayRing is a bounded queue of reports, oldest first.
type replayRing struct {
	mu      sync.Mutex
	max     int
	entries []replayEntry
	bytes   int
}

// push adds a report, sent or not, and drops what no longer fits: the sent
// reports older than replayRecent, then the oldest of all.
func (q *replayRing) push(r *agentv1.MetricsReport, sent bool, now time.Time) {
	if q.max <= 0 || r == nil {
		return
	}
	// The hub keeps no physical disks from a replay; they are the biggest
	// part of a report.
	r.PhysicalDisks, r.DiskIdentityVersion = nil, 0
	r.DiskLayers, r.DiskLayersVersion = nil, 0
	at := now
	if r.GetCollectedAt().IsValid() {
		at = r.GetCollectedAt().AsTime()
	}
	e := replayEntry{report: r, at: at, sent: sent, size: proto.Size(r)}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.entries = append(q.entries, e)
	q.bytes += e.size
	q.trimLocked(now)
}

func (q *replayRing) trimLocked(now time.Time) {
	keep := q.entries[:0]
	for _, e := range q.entries {
		if e.sent && now.Sub(e.at) > replayRecent {
			q.bytes -= e.size
			continue
		}
		keep = append(keep, e)
	}
	clear(q.entries[len(keep):])
	q.entries = keep
	drop := 0
	for len(q.entries)-drop > q.max || (q.bytes > replayRingBytes && drop < len(q.entries)) {
		q.bytes -= q.entries[drop].size
		drop++
	}
	if drop > 0 {
		q.entries = append([]replayEntry(nil), q.entries[drop:]...)
	}
}

// take empties the ring and returns the reports collected within window
// before now, oldest first.
func (q *replayRing) take(window time.Duration, now time.Time) []*agentv1.MetricsReport {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []*agentv1.MetricsReport
	for _, e := range q.entries {
		if now.Sub(e.at) <= window {
			out = append(out, e.report)
		}
	}
	q.entries, q.bytes = nil, 0
	return out
}

// putBack returns reports that were taken and not sent before what the ring
// holds now, as not sent.
func (q *replayRing) putBack(rest []*agentv1.MetricsReport, now time.Time) {
	if len(rest) == 0 {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	back := make([]replayEntry, 0, len(rest)+len(q.entries))
	for _, r := range rest {
		r.Replayed = false
		e := replayEntry{report: r, at: r.GetCollectedAt().AsTime(), size: proto.Size(r)}
		back = append(back, e)
		q.bytes += e.size
	}
	q.entries = append(back, q.entries...)
	q.trimLocked(now)
}

// clear drops everything.
func (q *replayRing) clear() {
	q.mu.Lock()
	q.entries, q.bytes = nil, 0
	q.mu.Unlock()
}

// len is the number of reports kept.
func (q *replayRing) len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.entries)
}

// collectOffline collects into the ring while the agent has no session and the
// last hub offered a replay window, at the last metrics interval it asked for.
// It shares the collecting flag with the session, so two collections never
// run at once.
func (a *agent) collectOffline(ctx context.Context) {
	var last time.Time
	for {
		every := time.Duration(a.metricsEvery.Load())
		if every < minInterval {
			every = defaultMetricsInterval
		}
		// Look again at least every second, and at once when a session
		// ends (offline): the interval and the session change under this loop.
		wait := min(every, time.Second)
		if !last.IsZero() {
			wait = min(wait, max(time.Until(last.Add(every)), minInterval))
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-a.offline:
			t.Stop()
		case <-t.C:
		}
		if a.online.Load() || a.replayWindow.Load() <= 0 || time.Since(last) < every {
			continue
		}
		if !a.collecting.CompareAndSwap(false, true) {
			continue
		}
		last = time.Now()
		collectCtx, cancel := context.WithTimeout(ctx, collectTimeout)
		report, err := a.opts.Collector.Collect(collectCtx)
		cancel()
		a.collecting.Store(false)
		if err != nil {
			continue // the session logs a failing collector when the hub is there
		}
		a.replay.push(report, false, time.Now())
	}
}
