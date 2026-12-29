package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"testing/fstest"
	"time"
)

// historySrc is a fakeSource that also serves the stored history, as the hub does.
type historySrc struct {
	fakeSource
	h *metricsHistory
}

func (s historySrc) MetricsHistory() *metricsHistory { return s.h }

// seedDays writes a minute of reports for each of the minutes of days days that
// end at historyT0, and makes the 15-minute tier from them.
func seedDays(t *testing.T, m *metricsHistory, clock *time.Time, agent string, days int) {
	t.Helper()
	start := historyT0.Add(-time.Duration(days) * 24 * time.Hour)
	for ts := start; ts.Before(historyT0); ts = ts.Add(time.Minute) {
		// CPU rises with the day, so a range can be told from another.
		m.record(agent, ts.Add(5*time.Second), pt(float64(ts.Sub(start)/(24*time.Hour)), 400))
	}
	*clock = historyT0.Add(time.Minute)
	if err := m.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
}

type rangeAnswer struct {
	Agent            string      `json:"agent"`
	Points           []pointJSON `json:"points"`
	Source           string      `json:"source"`
	StepSeconds      int64       `json:"step_seconds"`
	RetentionSeconds int64       `json:"retention_seconds"`
	Error            string      `json:"error"`
	Code             string      `json:"code"`
}

func getRange(t *testing.T, src AgentSource, agent string, q url.Values) (int, rangeAnswer) {
	t.Helper()
	rec := get(t, NewHandler(Deps{UI: fstest.MapFS{}, Agents: src}), "/api/agents/"+agent+"/metrics?"+q.Encode())
	var a rangeAnswer
	if rec.Body.Len() > 0 && rec.Body.Bytes()[0] == '{' {
		if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
			t.Fatalf("%v: %s", err, rec.Body)
		}
	}
	return rec.Code, a
}

func TestAWeekIsDrawnFromTheStoredTierAfterARestart(t *testing.T) {
	t.Parallel()
	m, clock := testHistory(t, 72*time.Hour, 90*24*time.Hour)
	seedDays(t, m, clock, "a", 7)

	// A restart: a new history over the same database has nothing in memory.
	restarted := newMetricsHistory(m.db, m.log, 72*time.Hour, 90*24*time.Hour)
	restarted.now = m.now
	src := historySrc{fakeSource{metrics: map[string][]MetricsSample{"a": nil}}, restarted}

	code, a := getRange(t, src, "a", url.Values{
		"from": {historyT0.Add(-7 * 24 * time.Hour).Format(time.RFC3339)},
		"to":   {historyT0.Format(time.RFC3339)},
		"step": {"15m"},
	})
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, a.Error)
	}
	if a.Source != "15m" || a.StepSeconds != 900 || a.RetentionSeconds != 90*24*3600 {
		t.Errorf("source %q step %d retention %d", a.Source, a.StepSeconds, a.RetentionSeconds)
	}
	if len(a.Points) != 7*96 {
		t.Fatalf("%d points, want %d", len(a.Points), 7*96)
	}
	if first, last := a.Points[0], a.Points[len(a.Points)-1]; *first.CPUPercent != 0 || *last.CPUPercent != 6 {
		t.Errorf("cpu runs from %v to %v, want 0 to 6", *first.CPUPercent, *last.CPUPercent)
	}
	p := a.Points[10]
	if p.MemoryUsedBytes != 400 || p.MemoryTotalBytes != 1000 || len(p.Networks) != 1 || p.Networks[0].Interface != "total" || *p.Networks[0].RxBytesPerSec != 100 {
		t.Errorf("a stored point is %+v", p)
	}
	for i := 1; i < len(a.Points); i++ {
		if !a.Points[i].At.After(a.Points[i-1].At) {
			t.Fatal("points are not oldest first")
		}
	}
}

func TestRangeMergesMinutesIntoALongerStep(t *testing.T) {
	t.Parallel()
	m, clock := testHistory(t, 72*time.Hour, 0)
	seedDays(t, m, clock, "a", 1)
	src := historySrc{fakeSource{metrics: map[string][]MetricsSample{"a": nil}}, m}
	code, a := getRange(t, src, "a", url.Values{
		"from": {historyT0.Add(-2 * time.Hour).Format(time.RFC3339)}, "to": {historyT0.Format(time.RFC3339)}, "step": {"10m"},
	})
	if code != 200 || a.Source != "1m" || a.StepSeconds != 600 || len(a.Points) != 12 {
		t.Fatalf("%d %q %d %d", code, a.Source, a.StepSeconds, len(a.Points))
	}
	// A step that is not a whole number of minutes is rounded up.
	_, a = getRange(t, src, "a", url.Values{"from": {historyT0.Add(-time.Hour).Format(time.RFC3339)}, "to": {historyT0.Format(time.RFC3339)}, "step": {"90s"}})
	if a.StepSeconds != 120 {
		t.Errorf("step = %d, want 120", a.StepSeconds)
	}
}

func TestRangeIsRefusedWhenItHoldsTooManyPoints(t *testing.T) {
	t.Parallel()
	m, clock := testHistory(t, 72*time.Hour, 90*24*time.Hour)
	seedDays(t, m, clock, "a", 1)
	src := historySrc{fakeSource{metrics: map[string][]MetricsSample{"a": nil}}, m}
	q := func(from time.Duration, step string) url.Values {
		return url.Values{"from": {historyT0.Add(-from).Format(time.RFC3339)}, "to": {historyT0.Format(time.RFC3339)}, "step": {step}}
	}
	// 1000 minutes is exactly 1000 points; one more is refused.
	if code, a := getRange(t, src, "a", q(1000*time.Minute, "1m")); code != 200 {
		t.Errorf("1000 points: %d %s", code, a.Code)
	}
	code, a := getRange(t, src, "a", q(1001*time.Minute, "1m"))
	if code != http.StatusBadRequest || a.Code != "too_many_points" {
		t.Errorf("1001 points: %d %s", code, a.Code)
	}
	// With no step the hub picks one that fits, even for 90 days.
	code, a = getRange(t, src, "a", url.Values{"from": {historyT0.Add(-90 * 24 * time.Hour).Format(time.RFC3339)}, "to": {historyT0.Format(time.RFC3339)}})
	if code != 200 || len(a.Points) > maxHistoryPoints || a.Source != "15m" {
		t.Errorf("90 days with no step: %d %q %d points", code, a.Source, len(a.Points))
	}
}

func TestRangeErrors(t *testing.T) {
	t.Parallel()
	m, _ := testHistory(t, 72*time.Hour, 90*24*time.Hour)
	src := historySrc{fakeSource{metrics: map[string][]MetricsSample{"a": nil}}, m}
	from, to := historyT0.Add(-time.Hour).Format(time.RFC3339), historyT0.Format(time.RFC3339)
	for name, c := range map[string]struct {
		agent string
		q     url.Values
		code  int
		err   string
	}{
		"from after to":    {"a", url.Values{"from": {to}, "to": {from}}, 400, "invalid_range"},
		"bad from":         {"a", url.Values{"from": {"yesterday"}}, 400, "invalid_range"},
		"bad to":           {"a", url.Values{"from": {from}, "to": {"x"}}, 400, "invalid_range"},
		"bad step":         {"a", url.Values{"from": {from}, "to": {to}, "step": {"0s"}}, 400, "invalid_range"},
		"since with range": {"a", url.Values{"from": {from}, "since": {from}}, 400, "invalid_range"},
		"unknown agent":    {"nobody", url.Values{"from": {from}, "to": {to}, "step": {"1m"}}, 404, ""},
	} {
		code, a := getRange(t, src, c.agent, c.q)
		if code != c.code || a.Code != c.err {
			t.Errorf("%s: %d %q (%s), want %d %q", name, code, a.Code, a.Error, c.code, c.err)
		}
	}
	off, _ := testHistory(t, 0, 0)
	code, a := getRange(t, historySrc{fakeSource{metrics: map[string][]MetricsSample{"a": nil}}, off}, "a", url.Values{"from": {from}, "to": {to}, "step": {"1m"}})
	if code != http.StatusConflict || a.Code != "history_off" {
		t.Errorf("tiers off: %d %s", code, a.Code)
	}
}

func TestRangePicksTheTier(t *testing.T) {
	t.Parallel()
	m, _ := testHistory(t, 72*time.Hour, 90*24*time.Hour)
	now := historyT0
	cases := []struct {
		name   string
		from   time.Duration
		step   time.Duration
		source string
	}{
		{"under a minute is memory", time.Hour, 10 * time.Second, "memory"},
		{"a minute", 24 * time.Hour, time.Minute, "1m"},
		{"fifteen minutes", 24 * time.Hour, 15 * time.Minute, "15m"},
		{"a coarser tier when the range starts beyond the finer", 5 * 24 * time.Hour, time.Minute, "15m"},
	}
	for _, c := range cases {
		p, err := m.plan(now.Add(-c.from), now, c.step, now)
		if err != nil || p.source != c.source {
			t.Errorf("%s: %q, %v", c.name, p.source, err)
		}
	}
	only15, _ := testHistory(t, 0, 90*24*time.Hour)
	if p, _ := only15.plan(now.Add(-time.Hour), now, time.Minute, now); p.source != "15m" || p.step != 15*time.Minute {
		t.Errorf("only the 15-minute tier: %+v", p)
	}
	only1, _ := testHistory(t, 72*time.Hour, 0)
	if p, _ := only1.plan(now.Add(-time.Hour), now, time.Hour, now); p.source != "1m" {
		t.Errorf("only the 1-minute tier: %+v", p)
	}
}
