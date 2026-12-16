package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

type fakeSource struct {
	mu       sync.Mutex
	releases []Release
	err      error
	calls    int
}

func (f *fakeSource) Releases(ctx context.Context) ([]Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if err := ctx.Err(); err != nil {
		// Like the real source, whose request is cut off.
		return nil, fmt.Errorf("cannot reach the release server: %w", err)
	}
	return f.releases, f.err
}

func (f *fakeSource) set(releases []Release, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releases, f.err = releases, err
}

type recordedEvent struct{ actor, event, target, detail string }

type fakeAudit struct {
	mu     sync.Mutex
	events []recordedEvent
}

func (a *fakeAudit) Record(_ context.Context, actor, event, target, detail string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, recordedEvent{actor, event, target, detail})
}

func (a *fakeAudit) has(event string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, e := range a.events {
		if e.event == event {
			return true
		}
	}
	return false
}

type rig struct {
	m     *Manager
	src   *fakeSource
	audit *fakeAudit
	clock *time.Time
	rel   *fakeRelease
}

// newRig makes a manager for a hub at the given version, with a release
// server that offers `offered`.
func newRig(t *testing.T, current, offered string, mutate ...func(*Options)) *rig {
	t.Helper()
	db := storagetest.Open(t, t.TempDir())
	t.Cleanup(func() { _ = db.Close() })

	r := &rig{src: &fakeSource{}, audit: &fakeAudit{}}
	now := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	r.clock = &now
	if offered != "" {
		r.rel = newFakeRelease(t, offered)
		r.src.set([]Release{r.rel.release()}, nil)
	}
	opts := Options{
		DB: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Source: r.src, Audit: r.audit,
		Stager:  &Stager{Dir: filepath.Join(t.TempDir(), "updates")},
		Version: current, GOOS: "linux", GOARCH: "amd64", Enabled: true,
		Now: func() time.Time { return *r.clock },
	}
	for _, f := range mutate {
		f(&opts)
	}
	r.m = New(opts)
	t.Cleanup(r.m.Close)
	return r
}

func (r *rig) status(t *testing.T) Status {
	t.Helper()
	st, err := r.m.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func (r *rig) waitStaged(t *testing.T) Status {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		st := r.status(t)
		if !st.Downloading && (st.Staged != nil || st.DownloadError != "") {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("download did not finish: %+v", st)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDefaults(t *testing.T) {
	st := newRig(t, "0.1.0", "").status(t)
	if st.Mode != ModeDownload || st.Channel != Stable || !st.ReleaseBuild || !st.ChecksEnabled || st.Latest != nil || st.UpdateAvailable || st.CheckedAt != nil {
		t.Errorf("status = %+v", st)
	}
	if st.Platform != "linux/amd64" || st.CurrentVersion != "0.1.0" {
		t.Errorf("status = %+v", st)
	}
	// A hub running a pre-release follows the beta channel unless told otherwise.
	if got := newRig(t, "0.2.0-beta.1", "").status(t).Channel; got != Beta {
		t.Errorf("channel of a beta build = %q", got)
	}
	if got := newRig(t, "0.2.0-alpha.1", "").status(t).Channel; got != Alpha {
		t.Errorf("channel of an alpha build = %q", got)
	}
}

func TestCheckFindsANewerRelease(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	st, err := r.m.Check(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !st.UpdateAvailable || st.Latest == nil || st.Latest.Version != "0.2.0" || st.CheckedAt == nil || st.CheckError != "" {
		t.Fatalf("status = %+v", st)
	}
	// Nothing is downloaded in manual mode.
	if st.Staged != nil {
		t.Errorf("staged = %+v", st.Staged)
	}
}

func TestNoUpdateWhenUpToDateOrAhead(t *testing.T) {
	for _, current := range []string{"0.2.0", "0.3.0", "0.3.0-beta.1"} {
		r := newRig(t, current, "0.2.0")
		st, err := r.m.Check(t.Context())
		if err != nil || st.UpdateAvailable || st.Latest == nil {
			t.Errorf("current %s: status = %+v, err = %v", current, st, err)
		}
	}
}

func TestADevelopmentBuildIsNeverBehind(t *testing.T) {
	for _, current := range []string{"dev", "v0.1.0-4-gabc1234-dirty"} {
		r := newRig(t, current, "9.9.9")
		st, err := r.m.Check(t.Context())
		if err != nil || st.UpdateAvailable || st.ReleaseBuild {
			t.Errorf("current %s: status = %+v, err = %v", current, st, err)
		}
		if _, err := r.m.Download(t.Context(), "admin"); !errors.Is(err, ErrNotReleaseBuild) {
			t.Errorf("current %s: Download error = %v", current, err)
		}
	}
}

func TestCheckFailureKeepsTheLastGoodAnswer(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	if _, err := r.m.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	*r.clock = r.clock.Add(time.Hour)
	r.src.set(nil, errors.New("cannot reach the release server: boom"))

	_, err := r.m.Check(t.Context())
	if err == nil || !IsUpstream(err) {
		t.Fatalf("error = %v, upstream = %v", err, IsUpstream(err))
	}
	st := r.status(t)
	if !strings.Contains(st.CheckError, "boom") || st.Latest == nil || st.Latest.Version != "0.2.0" || !st.UpdateAvailable {
		t.Errorf("status = %+v", st)
	}
	// A later good answer clears the error.
	*r.clock = r.clock.Add(time.Hour)
	r.src.set([]Release{r.rel.release()}, nil)
	if st, err := r.m.Check(t.Context()); err != nil || st.CheckError != "" {
		t.Errorf("status = %+v, err = %v", st, err)
	}
}

// A check from the dashboard is not cut off when the browser stops waiting,
// and a check cut off because the hub stops is not recorded as a failure of
// the release server.
func TestACancelledCheckIsNotAFailure(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if st, err := r.m.Check(gone); err != nil || st.CheckError != "" || !st.UpdateAvailable {
		t.Fatalf("check from a request that went away: status = %+v, err = %v", st, err)
	}

	*r.clock = r.clock.Add(24 * time.Hour)
	if _, err := r.m.check(gone); !errors.Is(err, context.Canceled) {
		t.Fatalf("background check while stopping: err = %v", err)
	}
	if st := r.status(t); st.CheckError != "" || st.Latest == nil || st.Latest.Version != "0.2.0" {
		t.Errorf("status after a cancelled check = %+v", st)
	}
}

func TestManualChecksAreSpacedOut(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	if _, err := r.m.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.Check(t.Context()); !errors.Is(err, ErrTooSoon) {
		t.Fatalf("second check error = %v", err)
	}
	if r.src.calls != 1 {
		t.Errorf("release server asked %d times", r.src.calls)
	}
	*r.clock = r.clock.Add(time.Minute)
	if _, err := r.m.Check(t.Context()); err != nil {
		t.Errorf("check after a minute: %v", err)
	}
}

func TestChecksOff(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0", func(o *Options) { o.Enabled = false })
	if _, err := r.m.Check(t.Context()); !errors.Is(err, ErrChecksOff) {
		t.Errorf("Check error = %v", err)
	}
	if _, err := r.m.Download(t.Context(), "admin"); !errors.Is(err, ErrChecksOff) {
		t.Errorf("Download error = %v", err)
	}
	if st := r.status(t); st.ChecksEnabled {
		t.Error("status says checks are on")
	}
	done := make(chan struct{})
	go func() { r.m.Run(t.Context()); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return with checks off")
	}
	if r.src.calls != 0 {
		t.Errorf("the release server was asked %d times with checks off", r.src.calls)
	}
}

func TestSettings(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	ctx := t.Context()
	st, err := r.m.SetSettings(ctx, "admin", Settings{Mode: ModeDownload, Channel: Beta})
	if err != nil || st.Mode != ModeDownload || st.Channel != Beta {
		t.Fatalf("status = %+v, err = %v", st, err)
	}
	if got, _ := r.m.Settings(ctx); got != (Settings{Mode: ModeDownload, Channel: Beta, CheckEveryMinutes: 360}) {
		t.Errorf("saved = %+v", got)
	}
	if !r.audit.has(EventSettings) {
		t.Error("the change was not audited")
	}

	for name, s := range map[string]Settings{
		"bad mode":    {Mode: "sometimes", Channel: Stable},
		"bad channel": {Mode: ModeManual, Channel: "nightly"},
		"empty":       {},
	} {
		if _, err := r.m.SetSettings(ctx, "admin", s); err == nil {
			t.Errorf("%s: accepted %+v", name, s)
		}
	}
	// The automatic mode needs a maintenance window, and a way to install.
	for name, s := range map[string]Settings{
		"no window":    {Mode: ModeAutomatic, Channel: Stable},
		"empty window": {Mode: ModeAutomatic, Channel: Stable, WindowStart: "03:00", WindowEnd: "03:00"},
		"bad time":     {Mode: ModeAutomatic, Channel: Stable, WindowStart: "3am", WindowEnd: "05:00"},
	} {
		if _, err := r.m.SetSettings(ctx, "admin", s); !errors.Is(err, ErrInvalidSettings) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if _, err := r.m.SetSettings(ctx, "admin", Settings{Mode: ModeAutomatic, Channel: Stable, WindowStart: "03:00", WindowEnd: "05:00"}); !errors.Is(err, ErrApplyDisabled) {
		t.Errorf("automatic without a helper: error = %v", err)
	}
	if got, _ := r.m.Settings(ctx); got != (Settings{Mode: ModeDownload, Channel: Beta, CheckEveryMinutes: 360}) {
		t.Errorf("a refused change altered the settings: %+v", got)
	}
}

func TestChangingTheChannelDropsTheOldAnswer(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	if _, err := r.m.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	st, err := r.m.SetSettings(t.Context(), "admin", Settings{Mode: ModeManual, Channel: Beta})
	if err != nil {
		t.Fatal(err)
	}
	if st.Latest != nil || st.UpdateAvailable {
		t.Errorf("the answer for the stable channel is shown on beta: %+v", st)
	}
	// And a check is asked for.
	select {
	case <-r.m.wake:
	default:
		t.Error("no new check was requested")
	}
}

func TestDownloadStagesAndAudits(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	if _, err := r.m.Download(t.Context(), "admin"); !errors.Is(err, ErrNothingToFetch) {
		t.Fatalf("download before any check: error = %v", err)
	}
	if _, err := r.m.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.Download(t.Context(), "admin"); err != nil {
		t.Fatal(err)
	}
	st := r.waitStaged(t)
	if st.DownloadError != "" || st.Staged == nil || st.Staged.Version != "0.2.0" || st.Staged.Verified != VerifiedChecksum {
		t.Fatalf("status = %+v", st)
	}
	var got recordedEvent
	for _, e := range r.audit.events {
		if e.event == EventDownloaded {
			got = e
		}
	}
	if got.actor != "admin" || got.target != "0.2.0" || !strings.Contains(got.detail, st.Staged.SHA256) {
		t.Errorf("audit = %+v", got)
	}
}

func TestDownloadFailureIsReportedAndAudited(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	const archive = "regulus_0.2.0_linux_amd64.tar.gz"
	good := r.rel.files[archive]
	r.rel.files[archive] = []byte("tampered")
	if _, err := r.m.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.Download(t.Context(), "admin"); err != nil {
		t.Fatal(err)
	}
	st := r.waitStaged(t)
	if !strings.Contains(st.DownloadError, "does not match its checksum") || st.Staged != nil || !st.UpdateAvailable {
		t.Fatalf("status = %+v", st)
	}
	if !r.audit.has(EventDownloadFailed) {
		t.Error("the failure was not audited")
	}
	// Trying again, once the server is right, clears the old error.
	r.rel.files[archive] = good
	if _, err := r.m.Download(t.Context(), "admin"); err != nil {
		t.Fatal(err)
	}
	if st := r.waitStaged(t); st.DownloadError != "" || st.Staged == nil {
		t.Errorf("status after the retry = %+v", st)
	}
}

func TestAStagedReleaseThatIsNoLongerNewerIsNotOffered(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	if _, err := r.m.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.Download(t.Context(), "admin"); err != nil {
		t.Fatal(err)
	}
	r.waitStaged(t)

	// The same cache seen by a hub that has since been updated to 0.2.0.
	after := New(Options{DB: r.m.opts.DB, Source: r.src, Stager: r.m.opts.Stager, Version: "0.2.0", GOOS: "linux", GOARCH: "amd64", Enabled: true})
	st, err := after.Status(t.Context())
	if err != nil || st.Staged != nil {
		t.Errorf("status = %+v, err = %v", st, err)
	}
}

func TestStateSurvivesARestart(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	if _, err := r.m.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	again := New(Options{DB: r.m.opts.DB, Source: r.src, Stager: r.m.opts.Stager, Version: "0.1.0", GOOS: "linux", GOARCH: "amd64", Enabled: true})
	st, err := again.Status(t.Context())
	if err != nil || !st.UpdateAvailable || st.Latest.Version != "0.2.0" || st.CheckedAt == nil {
		t.Errorf("status = %+v, err = %v", st, err)
	}
}

func TestBackgroundDownloadInDownloadMode(t *testing.T) {
	// Download is the default: nothing needs to be chosen.
	r := newRig(t, "0.1.0", "0.2.0")
	r.m.cycle(t.Context())
	st := r.status(t)
	if st.Staged == nil || st.Staged.Version != "0.2.0" {
		t.Fatalf("status = %+v", st)
	}
	if !hasActor(r.audit, EventDownloaded, SystemActor) {
		t.Errorf("events = %+v", r.audit.events)
	}

	// A second round with the version already staged downloads nothing more.
	before := len(r.audit.events)
	*r.clock = r.clock.Add(7 * time.Hour)
	r.m.cycle(t.Context())
	if len(r.audit.events) != before {
		t.Errorf("events after the second round: %+v", r.audit.events[before:])
	}
}

func TestBackgroundCheckInManualModeDownloadsNothing(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	if _, err := r.m.SetSettings(t.Context(), "admin", Settings{Mode: ModeManual, Channel: Stable}); err != nil {
		t.Fatal(err)
	}
	r.m.cycle(t.Context())
	st := r.status(t)
	if !st.UpdateAvailable || st.Staged != nil || st.Downloading {
		t.Fatalf("status = %+v", st)
	}
}

func TestRunChecksAfterTheFirstDelayAndOnWake(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	// Pretend the last check was long ago: the first one is due after the
	// short initial delay, which a test cannot wait for, so wake the loop.
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { r.m.Run(ctx); close(done) }()
	r.m.wake <- struct{}{}
	deadline := time.Now().Add(5 * time.Second)
	for r.status(t).Latest == nil {
		if time.Now().After(deadline) {
			t.Fatal("the loop did not check")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestFirstDelayWaitsOutTheIntervalAfterARecentCheck(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	if d := r.m.firstDelay(t.Context()); d != firstCheckDelay {
		t.Errorf("first delay = %v with no previous check", d)
	}
	if _, err := r.m.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	*r.clock = r.clock.Add(time.Hour)
	if d := r.m.firstDelay(t.Context()); d != 5*time.Hour {
		t.Errorf("first delay = %v an hour after a check, want 5h", d)
	}
}

func hasActor(a *fakeAudit, event, actor string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, e := range a.events {
		if e.event == event && e.actor == actor {
			return true
		}
	}
	return false
}

// A hub whose checks keep failing does not know about new releases, a
// security fix included: after StaleAfter without an answer the status says
// so, whether it had an answer before or never had one (#213).
func TestStatusSaysWhenTheLastSuccessfulCheckIsOld(t *testing.T) {
	boom := errors.New("cannot reach the release server: boom")
	t.Run("after a success", func(t *testing.T) {
		r := newRig(t, "0.1.0", "0.2.0")
		if _, err := r.m.Check(t.Context()); err != nil {
			t.Fatal(err)
		}
		ok := *r.clock
		r.src.set(nil, boom)
		for i := 0; i < 14; i++ { // a failed check every six hours for three and a half days
			*r.clock = r.clock.Add(6 * time.Hour)
			_, _ = r.m.Check(t.Context())
			st := r.status(t)
			if st.SucceededAt == nil || !st.SucceededAt.Equal(ok) {
				t.Fatalf("succeeded_at = %v, want %v", st.SucceededAt, ok)
			}
			if want := r.clock.Sub(ok) > StaleAfter; st.CheckStale != want {
				t.Fatalf("after %v: check_stale = %v, want %v", r.clock.Sub(ok), st.CheckStale, want)
			}
		}
		r.src.set([]Release{r.rel.release()}, nil)
		*r.clock = r.clock.Add(time.Hour)
		if st, err := r.m.Check(t.Context()); err != nil || st.CheckStale || st.SucceededAt == nil || !st.SucceededAt.Equal(*r.clock) {
			t.Errorf("after a good answer: %+v, %v", st, err)
		}
	})
	t.Run("never a success", func(t *testing.T) {
		r := newRig(t, "0.1.0", "0.2.0")
		r.src.set(nil, boom)
		_, _ = r.m.Check(t.Context())
		if st := r.status(t); st.CheckStale || st.SucceededAt != nil {
			t.Fatalf("right after the first failure: %+v", st)
		}
		for i := 0; i < 13; i++ {
			*r.clock = r.clock.Add(6 * time.Hour)
			_, _ = r.m.Check(t.Context())
		}
		if st := r.status(t); !st.CheckStale {
			t.Errorf("failing for %v without ever an answer: not stale", 13*6*time.Hour)
		}
	})
	t.Run("checks off", func(t *testing.T) {
		r := newRig(t, "0.1.0", "0.2.0", func(o *Options) { o.Enabled = false })
		*r.clock = r.clock.Add(30 * 24 * time.Hour)
		if st := r.status(t); st.CheckStale {
			t.Error("a hub with checks turned off warns about stale checks")
		}
	})
}

// The interval is saved in whole minutes, counted from the moment of the save,
// and a save of something else does not pin it (#686).
func TestCheckEveryIsSavedInMinutesFromTheMomentOfTheSave(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0")
	ctx := t.Context()
	if st := r.status(t); st.CheckEveryMinutes != 360 || st.CheckEveryLocked {
		t.Fatalf("default = %d min, locked %v; want 360, false", st.CheckEveryMinutes, st.CheckEveryLocked)
	}
	// Saving the mode alone writes no interval.
	if _, err := r.m.SetSettings(ctx, "admin", Settings{Mode: ModeDownload, Channel: Stable}); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := r.m.get(ctx, keyEvery); ok {
		t.Error("a save of the mode pinned the interval")
	}
	if _, err := r.m.Check(ctx); err != nil {
		t.Fatal(err)
	}
	*r.clock = r.clock.Add(2 * time.Hour)
	saved := *r.clock
	st, err := r.m.SetSettings(ctx, "admin", Settings{Mode: ModeDownload, Channel: Stable, CheckEveryMinutes: 150})
	if err != nil {
		t.Fatal(err)
	}
	if v, _, _ := r.m.get(ctx, keyEvery); v != "150" {
		t.Errorf("stored %q, want 150 (minutes)", v)
	}
	if st.CheckEveryMinutes != 150 || st.NextCheck == nil || !st.NextCheck.Equal(saved.Add(150*time.Minute)) {
		t.Errorf("status = %d min, next %v; want 150 and %v", st.CheckEveryMinutes, st.NextCheck, saved.Add(150*time.Minute))
	}
	select {
	case <-r.m.resched:
	default:
		t.Error("the loop was not asked to count again")
	}
	if d := r.m.firstDelay(ctx); d != 150*time.Minute {
		t.Errorf("delay = %v right after the save, want 2h30m", d)
	}
	// Another save leaves the start of the count alone.
	*r.clock = r.clock.Add(time.Hour)
	if st, err = r.m.SetSettings(ctx, "admin", Settings{Mode: ModeManual, Channel: Stable}); err != nil {
		t.Fatal(err)
	}
	if st.CheckEveryMinutes != 150 || !st.NextCheck.Equal(saved.Add(150*time.Minute)) {
		t.Errorf("after another save: %d min, next %v", st.CheckEveryMinutes, st.NextCheck)
	}
	// Outside the bounds is refused, not clamped.
	for _, n := range []int{-5, 30, 59, 10081, 100000} {
		if _, err := r.m.SetSettings(ctx, "admin", Settings{Mode: ModeManual, Channel: Stable, CheckEveryMinutes: n}); !errors.Is(err, ErrInvalidSettings) {
			t.Errorf("%d minutes: error = %v", n, err)
		}
	}
	if got, _ := r.m.Settings(ctx); got.CheckEveryMinutes != 150 {
		t.Errorf("a refused value changed the interval to %d", got.CheckEveryMinutes)
	}
}

// A value in the configuration file wins over the dashboard (ARCH-9).
func TestCheckEveryOfTheFileWins(t *testing.T) {
	r := newRig(t, "0.1.0", "0.2.0", func(o *Options) { o.CheckEvery = 4 * time.Hour })
	ctx := t.Context()
	st := r.status(t)
	if st.CheckEveryMinutes != 240 || !st.CheckEveryLocked {
		t.Fatalf("status = %d min, locked %v; want 240, true", st.CheckEveryMinutes, st.CheckEveryLocked)
	}
	_, err := r.m.SetSettings(ctx, "admin", Settings{Mode: ModeManual, Channel: Stable, CheckEveryMinutes: 90})
	var coded interface{ Code() string }
	if !errors.Is(err, ErrInvalidSettings) || !errors.As(err, &coded) || coded.Code() != "update_interval_locked" {
		t.Errorf("error = %v, want update_interval_locked", err)
	}
	// The value the page already shows is not a change.
	if _, err := r.m.SetSettings(ctx, "admin", Settings{Mode: ModeManual, Channel: Stable, CheckEveryMinutes: 240}); err != nil {
		t.Errorf("saving the locked value: %v", err)
	}
	// What was saved before the file said otherwise does not count.
	if err := r.m.put(ctx, keyEvery, "90"); err != nil {
		t.Fatal(err)
	}
	if st := r.status(t); st.CheckEveryMinutes != 240 {
		t.Errorf("a saved value beat the file: %d min", st.CheckEveryMinutes)
	}
}

func TestStaleAfterFollowsTheInterval(t *testing.T) {
	for every, want := range map[time.Duration]time.Duration{
		time.Hour:          StaleAfter,
		6 * time.Hour:      StaleAfter,
		24 * time.Hour:     12 * 24 * time.Hour,
		7 * 24 * time.Hour: maxStaleAfter,
	} {
		if got := StaleAfterFor(every); got != want {
			t.Errorf("StaleAfterFor(%v) = %v, want %v", every, got, want)
		}
	}
}
