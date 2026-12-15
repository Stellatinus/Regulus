package hub

import (
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// Replayed reports (#334, docs/metrics.md "Replay after an outage"): an agent
// that had no session keeps the reports it collected and sends them again,
// flagged as replayed, once it is connected again. The hub takes them into
// the stored history only, under the time they were collected:
//
//   - only when its Welcome said it takes them (replay_window), which it does
//     while the stored history is on;
//   - not against the report rate limit (reportTooSoon) but with a limit of
//     their own, per session (replayMaxPerSession, replayRate);
//   - never into the live state: not the server's last report, not the hour
//     in memory and its charts, not the alerts, not the disks;
//   - stamped with collected_at moved by the agent's clock offset (read from
//     its heartbeats), and only between the replay window and the minute the
//     session started: the minutes after it are made of live reports.

const (
	// replayWindow is how far back a replayed report may be. It is the hour
	// the 1-minute rows are kept at least (minuteSource), so a 15-minute
	// window a replay falls into can be made again from its minutes.
	replayWindow = time.Hour
	// replayMaxPerSession bounds the replayed reports one session may send:
	// well above what an agent keeps (its ring holds 360 by default).
	replayMaxPerSession = 1000
	// replayRate and replayBurst bound how fast they come, per session.
	replayRate  = 100 // per second
	replayBurst = 100
	// replayClockSlack is the difference between the agent's clock and the
	// hub's that is taken as network delay, not as a clock that is wrong.
	replayClockSlack = 2 * time.Second
)

// replayWindowFor is the window announced in Welcome: zero when this hub does
// not store a history (nothing would be done with a replay).
func (s *agentServer) replayWindowFor() time.Duration {
	if s.history == nil || !s.history.enabled() {
		return 0
	}
	return replayWindow
}

// noteClock records how far the agent's clock is behind the hub's, from a
// heartbeat's sent_at. Serve goroutine only.
func (sess *session) noteClock(sent *agentv1.Heartbeat, now time.Time) {
	if t := sent.GetSentAt(); t.IsValid() {
		sess.clockOffset = now.Sub(t.AsTime())
	}
}

// allowReplay is a token bucket of replayRate a second with room for
// replayBurst, and the count of the session. Serve goroutine only.
func (sess *session) allowReplay(now time.Time) bool {
	if sess.replayCount >= replayMaxPerSession {
		return false
	}
	if sess.replayAt.IsZero() {
		sess.replayTokens = replayBurst
	} else {
		sess.replayTokens = min(replayBurst, sess.replayTokens+now.Sub(sess.replayAt).Seconds()*replayRate)
	}
	sess.replayAt = now
	if sess.replayTokens < 1 {
		return false
	}
	sess.replayTokens--
	sess.replayCount++
	return true
}

// replayTime is when a replayed report was collected, on the hub's clock, and
// whether it may be stored.
func (sess *session) replayTime(r *agentv1.MetricsReport, now time.Time) (time.Time, bool) {
	if !r.GetCollectedAt().IsValid() {
		return time.Time{}, false
	}
	at := r.GetCollectedAt().AsTime()
	if off := sess.clockOffset; off > replayClockSlack || off < -replayClockSlack {
		at = at.Add(off)
	}
	if at.Before(now.Add(-replayWindow)) || at.Unix() >= sess.liveFrom {
		return time.Time{}, false
	}
	return at, true
}

// handleReplay takes a replayed report into the stored history.
func (s *agentServer) handleReplay(sess *session, r *agentv1.MetricsReport) {
	if s.replayWindowFor() == 0 {
		// This hub did not offer it: an agent that replays anyway is not
		// following the contract, and the report is not live either.
		s.stats.reportReplayDropped()
		s.logReportProblem(sess, "an agent replayed reports this hub did not ask for; they are dropped")
		return
	}
	now := time.Now()
	if !sess.allowReplay(now) {
		s.stats.reportReplayDropped()
		s.logReportProblem(sess, "an agent replays reports faster or more than allowed; the rest are dropped")
		return
	}
	at, ok := sess.replayTime(r, now)
	if !ok {
		s.stats.reportReplayDropped()
		return // too old, in the future, or of a minute that has live reports
	}
	markLegacyAgentCPU(r, sess.info.Version)
	if sanitizeReport(r) {
		s.logReportProblem(sess, "an agent report listed too many disks or interfaces; the rest was cut")
	}
	r.PhysicalDisks, r.DiskIdentityVersion = nil, 0
	r.DiskLayers, r.DiskLayersVersion = nil, 0
	sample := MetricsSample{At: at, Report: r}
	point := toPoint(sample, sess.lastReplay)
	sess.lastReplay = &sample
	s.history.recordReplay(sess.info.ID, at, point)
	s.stats.reportReplayed()
}
