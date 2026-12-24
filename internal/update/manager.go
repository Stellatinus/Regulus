// manager.go is the Manager of updates, the part of package update that the hub
// drives. Reading order: the types an administrator sees (Mode, Settings, Info,
// Status), New and Run (the periodic loop: cycle, automatic), the entry points
// for the API (Settings, SetSettings, Status, Check, Download, Apply), the
// download and staging steps, the state kept in the settings table (get, put,
// load, saveState), and EnsureRelease and Files for the rollout to agents.
// See docs/code-map.md.

package update

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/notify"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// Mode decides what the hub does when a newer release exists.
type Mode string

const (
	// ModeManual only tells the administrator that a new version exists.
	ModeManual Mode = "manual"
	// ModeDownload also downloads and checks it, then waits to be told to
	// apply it.
	ModeDownload Mode = "download"
	// ModeAutomatic also installs it, by itself, inside the maintenance
	// window. A version that was rolled back is not tried again.
	ModeAutomatic Mode = "automatic"
)

// Errors returned by the manager.
var (
	// ErrInvalidSettings wraps the explanation of settings that cannot be saved.
	ErrInvalidSettings = errors.New("invalid update settings")

	ErrChecksOff       = errors.New("update checks are turned off (updates.check in the configuration)")
	ErrBusy            = errors.New("an update check or download is already running")
	ErrTooSoon         = errors.New("the release server was asked a moment ago; wait a little before asking again")
	ErrNothingToFetch  = errors.New("there is no newer release to download")
	ErrNotReleaseBuild = errors.New("this build is not a release, so it cannot tell whether a release is newer")

	ErrApplyDisabled  = errors.New("installing updates from the dashboard is turned off (updates.apply); it needs the regulus-update.path unit the installer sets up")
	ErrNothingToApply = errors.New("there is no downloaded update to install")
	ErrNotVerified    = errors.New("the downloaded update was not verified by its signature, so it will not be installed")
	ErrApplying       = errors.New("an update is already being installed")
)

// Settings are the update choices an administrator makes in the dashboard.
type Settings struct {
	Mode    Mode    `json:"mode"`
	Channel Channel `json:"channel"`
	// WindowStart and WindowEnd ("15:04") bound when the automatic mode may
	// install. They may cross midnight and are interpreted in WindowTimezone
	// (or the hub's local time when WindowTimezone is empty, #865).
	WindowStart    string `json:"window_start,omitempty"`
	WindowEnd      string `json:"window_end,omitempty"`
	WindowTimezone string `json:"window_timezone,omitempty"`
	// CheckEveryMinutes is how often the hub asks the release server, in whole
	// minutes; 0 keeps the interval the hub already has (#686).
	CheckEveryMinutes int `json:"check_every_minutes,omitempty"`
}

func validMode(m Mode) bool { return m == ModeManual || m == ModeDownload || m == ModeAutomatic }

// minutesOf parses "HH:MM" into minutes since midnight.
func minutesOf(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

// InWindow reports whether the time falls inside the maintenance window using
// WindowTimezone (falling back to time.Local when empty) and standard IANA DST
// rules (#865).
func (s Settings) InWindow(now time.Time) bool {
	loc := time.Local
	if tz := strings.TrimSpace(s.WindowTimezone); tz != "" && tz != "Local" {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	return notify.InDailyWindow(now, loc, s.WindowStart, s.WindowEnd)
}

// settingsError is the explanation of settings that cannot be saved. It is an
// ErrInvalidSettings; Code lets the dashboard show it in the page's language
// (#354).
type settingsError struct{ code, msg string }

func (e *settingsError) Error() string        { return ErrInvalidSettings.Error() + ": " + e.msg }
func (e *settingsError) Unwrap() error        { return ErrInvalidSettings }
func (e *settingsError) Code() string         { return e.code }
func (e *settingsError) Args() map[string]any { return nil }

// SettingsErrorCodes are the codes of settingsError, for the test that checks
// the dashboard has a text for each.
var SettingsErrorCodes = []string{"update_mode_invalid", "update_window_required", "update_timezone_invalid", "update_channel_invalid", "update_interval_invalid", "update_interval_locked"}

// Validate reports whether the settings can be saved.
func (s Settings) Validate() error {
	if !validMode(s.Mode) {
		return &settingsError{"update_mode_invalid", fmt.Sprintf("mode must be %q, %q or %q", ModeManual, ModeDownload, ModeAutomatic)}
	}
	if s.Mode == ModeAutomatic {
		start, ok1 := minutesOf(s.WindowStart)
		end, ok2 := minutesOf(s.WindowEnd)
		if !ok1 || !ok2 || start == end {
			return &settingsError{"update_window_required", "the automatic mode needs a maintenance window, two different times such as 03:00 and 05:00"}
		}
	}
	if tz := strings.TrimSpace(s.WindowTimezone); tz != "" {
		if tz == "Local" || tz == "localtime" || strings.ContainsAny(tz, "\r\n\x00") || len(tz) > 64 {
			return &settingsError{"update_timezone_invalid", "this is not a valid IANA time zone"}
		}
		if _, err := time.LoadLocation(tz); err != nil {
			return &settingsError{"update_timezone_invalid", "this is not a valid IANA time zone"}
		}
	}
	if !s.Channel.Valid() {
		return &settingsError{"update_channel_invalid", fmt.Sprintf("channel must be %q, %q or %q", Stable, Beta, Alpha)}
	}
	if s.CheckEveryMinutes != 0 && !validCheckEveryMinutes(s.CheckEveryMinutes) {
		return &settingsError{"update_interval_invalid", fmt.Sprintf("check_every_minutes must be between %d and %d", MinCheckEveryMinutes, MaxCheckEveryMinutes)}
	}
	return nil
}

// Info is a release as shown to the administrator.
type Info struct {
	Version     string    `json:"version"`
	Tag         string    `json:"tag"`
	Prerelease  bool      `json:"prerelease"`
	Channel     Channel   `json:"channel"`
	URL         string    `json:"url"`
	Notes       string    `json:"notes,omitempty"`
	PublishedAt time.Time `json:"published_at"`
}

func infoOf(r Release) *Info {
	return &Info{Version: r.Version.String(), Tag: r.Tag, Prerelease: r.Version.Prerelease(), Channel: r.Version.Channel(), URL: r.URL, Notes: r.Notes, PublishedAt: r.PublishedAt}
}

// Status is what the hub knows about updates, as the API reports it.
type Status struct {
	// CurrentVersion is the version of this hub as it was built.
	CurrentVersion string `json:"current_version"`
	// ReleaseBuild is false for a development build, which cannot compare
	// itself with releases: no update is ever reported for it.
	ReleaseBuild bool `json:"release_build"`
	// ChecksEnabled is false when updates.check is off: the hub never contacts
	// the release server.
	ChecksEnabled  bool    `json:"checks_enabled"`
	Mode           Mode    `json:"mode"`
	Channel        Channel `json:"channel"`
	WindowStart    string  `json:"window_start,omitempty"`
	WindowEnd      string  `json:"window_end,omitempty"`
	WindowTimezone string  `json:"window_timezone,omitempty"`
	// Platform is the build of the release this hub would download.
	Platform string `json:"platform"`

	CheckedAt *time.Time `json:"checked_at"`
	// SucceededAt is the last check that got an answer, and CheckStale says
	// it is older than StaleAfter: the hub may not know about a release, a
	// security fix included (#213). Set only when checks are enabled.
	SucceededAt *time.Time `json:"succeeded_at"`
	CheckStale  bool       `json:"check_stale,omitempty"`
	// CheckEveryMinutes is the interval the hub uses now, CheckEveryLocked says
	// that the configuration file fixes it (the dashboard cannot change it, and
	// the file wins, ARCH-9), and NextCheck when the hub asks the release
	// server next (#686).
	CheckEveryMinutes int        `json:"check_every_minutes"`
	CheckEveryLocked  bool       `json:"check_every_locked"`
	NextCheck         *time.Time `json:"next_check,omitempty"`
	CheckError        string     `json:"check_error,omitempty"`
	Checking          bool       `json:"checking"`
	// Latest is the newest release on the channel at the last check.
	Latest          *Info `json:"latest"`
	UpdateAvailable bool  `json:"update_available"`

	// Host says what an update from the dashboard left behind on this machine
	// (units that differ from the ones this version ships, or that are
	// missing), so the Updates page can tell an administrator the manual step.
	// Absent when there is nothing to tell (#254).
	Host *HostDrift `json:"host,omitempty"`

	// HostRepair is the last repair of the host that was asked for from the
	// dashboard, and HostRepairing is true from the request until the helper
	// has reported. Both are about units, directories and settings, never
	// about installing a version.
	HostRepair    *HostRepairResult `json:"host_repair,omitempty"`
	HostRepairing bool              `json:"host_repairing,omitempty"`

	// LowerLevel is set when the release an installation would put on this
	// hub (the downloaded one, or else the newest on the channel) is of a less
	// stable level than the one the hub runs now (#487): installing it needs an
	// explicit confirmation, and the automatic mode never does it by itself.
	LowerLevel *LowerLevel `json:"lower_level,omitempty"`

	// PolicyRefusal is set when the release an installation would put on this
	// hub (the downloaded one, or else the newest on the channel) is one the
	// local policy forbids, as far as the hub can read the policy (#378). The
	// hub then does not download it, does not leave a request for the helper
	// and the Updates page says it is the server's own policy. Absent when
	// the policy allows it, there is none, or the hub cannot read it (the
	// helper, which can, decides then).
	PolicyRefusal *PolicyRefusal `json:"policy_refusal,omitempty"`

	// Staged is the downloaded and checked release waiting in the cache.
	Staged        *Staged `json:"staged"`
	Downloading   bool    `json:"downloading"`
	DownloadError string  `json:"download_error,omitempty"`

	// ApplyEnabled is true when this hub can have an update installed (the
	// helper is set up; see updates.apply). ApplyAvailable adds that a
	// verified release is waiting. Applying is true from the request until the
	// helper has finished, and ApplyStalled when nothing picked the request up.
	ApplyEnabled bool `json:"apply_enabled"`
	// Postgres is true when the hub's database is PostgreSQL: a rollback
	// cannot put that database back (#247), and the Updates page says so.
	Postgres       bool `json:"postgres,omitempty"`
	ApplyAvailable bool `json:"apply_available"`
	Applying       bool `json:"applying"`
	ApplyStalled   bool `json:"apply_stalled,omitempty"`
	// ApplyBlocked is set (to ApplyBlockedDataDir) when a request left for the
	// helper would not be picked up on this machine, so the page turns Install
	// off and says why, instead of an installation that waits for nothing. The
	// fix is `sudo regulus host-sync` (#378).
	ApplyBlocked string `json:"apply_blocked,omitempty"`
	// LastApply is the outcome of the last installation.
	LastApply *ApplyResult `json:"last_apply"`

	// StatusSocket is why this hub has no local status socket, empty while it
	// has one (#338). Without it `regulus status` shows no live data, and an
	// update from a version older than the #312 fix rolls back on this hub.
	StatusSocket string `json:"status_socket,omitempty"`

	// TrustFallback is why the hub verifies releases with the Sigstore trusted
	// root compiled into the binary instead of a current one: the reason the
	// Sigstore TUF repository could not be reached (#214). Empty while the
	// root is a current one, or before the first verification. A stale
	// snapshot does not know about keys Sigstore has revoked.
	TrustFallback string `json:"trust_fallback,omitempty"`

	// Index is the signed index of releases the hub verified at the last
	// check, and IndexProblem (with IndexDetail) what is wrong with it or with
	// the list of releases it was compared with: expired, replayed, hidden,
	// missing or invalid (#263). A problem means the hub may not know about a
	// release that exists.
	Index        *IndexInfo `json:"index,omitempty"`
	IndexProblem string     `json:"index_problem,omitempty"`
	IndexDetail  string     `json:"index_detail,omitempty"`
}

// HostDrift is the units that differ from, or are missing against, this
// version's (see internal/hostsync, Drift).
type HostDrift struct {
	Differ  []string `json:"differ,omitempty"`
	Missing []string `json:"missing,omitempty"`
	// Items are the things this version needs on the machine that it lacks or
	// has wrong, each with whether the dashboard can repair it
	// (hostsync.Check): units, directories, settings.
	Items []HostItem `json:"items,omitempty"`
	// ApplyBlocked says why a request left for the helper would not be picked
	// up on this machine (ApplyBlockedDataDir); not part of the API, Status
	// reports it as apply_blocked.
	ApplyBlocked string `json:"-"`
}

// ApplyBlockedDataDir is the reason of Status.ApplyBlocked when the helper's
// path unit does not watch this hub's data directory (a data_dir other than
// the default, #378).
const ApplyBlockedDataDir = "data_dir"

// ApplyBlockedDataDirUnsafe is the same when the directory cannot be put in a
// unit file at all (a space, a quote, a relative path), so host-sync cannot
// make the units follow it either.
const ApplyBlockedDataDirUnsafe = "data_dir_unsafe"

// ErrApplyBlocked is the error of an installation that nothing would pick up.
// The error returned is an *ApplyBlockedError.
var ErrApplyBlocked = errors.New("the update helper does not watch this hub's data directory, so an installation would wait for nothing")

// CodeApplyBlocked is the code of ErrApplyBlocked in the API.
const CodeApplyBlocked = "update_apply_blocked"

// ApplyBlockedError is ErrApplyBlocked with the reason.
type ApplyBlockedError struct{ Reason string }

func (e *ApplyBlockedError) Error() string        { return ErrApplyBlocked.Error() }
func (e *ApplyBlockedError) Is(target error) bool { return target == ErrApplyBlocked }
func (e *ApplyBlockedError) Code() string         { return CodeApplyBlocked }
func (e *ApplyBlockedError) Args() map[string]any { return map[string]any{"reason": e.Reason} }

// HostItem is one item of HostDrift.Items.
type HostItem struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Fixable bool   `json:"fixable"`
}

// hostDriftEvery is how long an answer of Options.HostDrift is kept.
const hostDriftEvery = 30 * time.Second

// hostDrift returns the cached answer of Options.HostDrift, or nil.
func (m *Manager) hostDrift() *HostDrift {
	if m.opts.HostDrift == nil || m.opts.ApplyDir == "" || !m.release {
		return nil
	}
	m.driftMu.Lock()
	defer m.driftMu.Unlock()
	if now := m.opts.Now(); m.driftAt.IsZero() || now.Sub(m.driftAt) >= hostDriftEvery {
		d := m.opts.HostDrift()
		m.drift, m.driftAt = d, now
	}
	if len(m.drift.Differ) == 0 && len(m.drift.Missing) == 0 && len(m.drift.Items) == 0 {
		return nil
	}
	d := m.drift
	return &d
}

// LowerLevel names both ends of an update that moves to a less stable level.
type LowerLevel struct {
	FromVersion string  `json:"from_version"`
	FromLevel   Channel `json:"from_level"`
	ToVersion   string  `json:"to_version"`
	ToLevel     Channel `json:"to_level"`
}

// ErrLowerLevelUnconfirmed is the error of an installation that moves to a less
// stable level and was not confirmed. The error returned is a *LowerLevelError
// that carries both ends.
var ErrLowerLevelUnconfirmed = errors.New("this update moves to a less stable level and must be confirmed")

// CodeLowerLevel is the code of ErrLowerLevelUnconfirmed in the API.
const CodeLowerLevel = "update_lower_level"

// LowerLevelError is ErrLowerLevelUnconfirmed with what it is about.
type LowerLevelError struct{ LowerLevel }

func (e *LowerLevelError) Error() string {
	return fmt.Sprintf("this update moves from %s %s to %s %s, a less stable level, and must be confirmed", e.FromLevel, e.FromVersion, e.ToLevel, e.ToVersion)
}
func (e *LowerLevelError) Is(target error) bool { return target == ErrLowerLevelUnconfirmed }
func (e *LowerLevelError) Code() string         { return CodeLowerLevel }
func (e *LowerLevelError) Args() map[string]any {
	return map[string]any{"from_level": string(e.FromLevel), "from_version": e.FromVersion, "to_level": string(e.ToLevel), "to_version": e.ToVersion}
}

// PolicyRefusal is a release the local policy forbids: the code (one of
// ApplyPolicyChannel, ApplyPolicyMajor, the codes the helper writes) with its
// arguments, and the English text.
type PolicyRefusal struct {
	Version string            `json:"version"`
	Code    string            `json:"code"`
	Args    map[string]string `json:"args,omitempty"`
	Message string            `json:"message"`
}

// ErrPolicyRefused is the error of a download or an installation that the
// local policy forbids. The error returned is a *PolicyError.
var ErrPolicyRefused = errors.New("this server's update policy does not allow this version")

// PolicyError is ErrPolicyRefused with what it is about. Its API code is
// "update_" and the code of the refusal (update_policy_channel,
// update_policy_major).
type PolicyError struct{ PolicyRefusal }

func (e *PolicyError) Error() string        { return e.Message }
func (e *PolicyError) Is(target error) bool { return target == ErrPolicyRefused }
func (e *PolicyError) Code() string         { return "update_" + e.PolicyRefusal.Code }
func (e *PolicyError) Args() map[string]any {
	a := map[string]any{}
	for k, v := range e.PolicyRefusal.Args {
		a[k] = v
	}
	return a
}

// ApplyOptions say how an installation is requested.
type ApplyOptions struct {
	// ConfirmLowerLevel is the administrator's explicit yes to an update that
	// moves to a less stable level (stable to beta or alpha, beta to alpha).
	// Without it such an update is refused. Never set by the hub itself.
	ConfirmLowerLevel bool
}

// Auditor records events; *auth.Service implements it.
type Auditor interface {
	Record(ctx context.Context, actor, event, target, detail string)
}

// Audit events recorded by the manager.
const (
	EventSettings       = "update_settings_changed"
	EventDownloaded     = "update_downloaded"
	EventDownloadFailed = "update_download_failed"
	EventApplyRequested = "update_apply_requested"
	// EventLowerLevelConfirmed records that an administrator confirmed an
	// update to a less stable level (#487), next to update_apply_requested.
	EventLowerLevelConfirmed = "update_lower_level_confirmed"
	EventApplied             = "update_applied"
	EventRolledBack          = "update_rolled_back"
	EventApplyFailed         = "update_apply_failed"
)

// SystemActor is the actor of what the hub does by itself.
const SystemActor = "system"

const (
	keyMode    = "update.mode"
	keyChannel = "update.channel"
	keyState   = "update.state"
	keyWinFrom = "update.window_start"
	keyWinTo   = "update.window_end"
	keyWinTZ   = "update.window_timezone"
	// keyEvery is how often the hub asks the release server, in minutes, when
	// the dashboard chose an interval, and keyFrom the moment it was saved: the
	// count starts there (#686).
	keyEvery = "update.check_every_minutes"
	keyFrom  = "update.check_from"
	// keyReported is the time of the last result that was recorded in the
	// audit log.
	keyReported = "update.apply_reported"

	// applyStall is how long a request may wait before the hub says that
	// nothing is picking it up.
	applyStall = 3 * time.Minute
	// installingMax bounds how long an "installing" result is believed.
	installingMax = 30 * time.Minute
	autoTick      = 5 * time.Minute

	// DefaultCheckEvery is how often the hub asks the release server.
	DefaultCheckEvery = 6 * time.Hour
	// StaleAfter is how old the last successful check may be before the
	// Updates page warns: twelve checks missed in a row, never less than
	// StaleAfter and never more than maxStaleAfter (#686).
	StaleAfter    = 3 * 24 * time.Hour
	maxStaleAfter = 30 * 24 * time.Hour
	// The interval is chosen in whole minutes, from an hour to seven days.
	MinCheckEveryMinutes = 60
	MaxCheckEveryMinutes = 7 * 24 * 60
	firstCheckDelay      = time.Minute
	minCheckGap          = 30 * time.Second
	downloadTimeout      = 30 * time.Minute
	checkTimeout         = 30 * time.Second
)

// StaleAfterFor is how old the last successful check may be before the
// Updates page warns for a hub that asks every `every` (#686): twelve
// intervals, never less than StaleAfter and never more than 30 days.
func StaleAfterFor(every time.Duration) time.Duration {
	s := 12 * every
	if s < StaleAfter {
		s = StaleAfter
	}
	if s > maxStaleAfter {
		s = maxStaleAfter
	}
	return s
}

// validCheckEveryMinutes says whether an interval is inside the bounds the hub
// accepts (ENG-6).
func validCheckEveryMinutes(n int) bool {
	return n >= MinCheckEveryMinutes && n <= MaxCheckEveryMinutes
}

// Options configure a Manager.
type Options struct {
	// Postgres is true when the hub's database is PostgreSQL, which the
	// update helper cannot copy (see Status.Postgres).
	Postgres bool
	DB       *sql.DB
	// ReadDB, if set, is the pool for the plain reads of the settings (the
	// read pool of storage.HubDB, #345); DB is used when it is nil.
	ReadDB *sql.DB
	Log    *slog.Logger
	Source Source
	Stager *Stager
	// Verifier checks the signature of the release index (#263); nil turns
	// the index off. Client fetches its files (nil: http.DefaultClient).
	Verifier Verifier
	Client   *http.Client
	Audit    Auditor
	// Version is the version the binary was built with.
	Version      string
	GOOS, GOARCH string
	// ApplyDir is the directory shared with the root helper (see ApplyDir);
	// empty when installing from the dashboard is turned off.
	ApplyDir string
	// HelperSocket is the Unix socket of the unified root helper (#1013);
	// empty uses roothelper.DefaultSocketPath when available, falling back to
	// WriteRequest for older installations before host-sync.
	HelperSocket string
	// HostDrift, when set, says which systemd units on this machine are not
	// the ones this version ships (#254). It only reads. It is asked at most
	// every host-drift interval and only while installing from the dashboard
	// is on, since only then does an update leave units behind.
	HostDrift func() HostDrift
	// Policy reads the local update policy for the check before a download or
	// a request (#378). ok is false when the hub cannot read it (the file is
	// root-only, or does not parse): nothing is then judged here and the
	// helper, which can, decides. Nil: no check. The helper stays the
	// authority; this only saves a download and a request that it would
	// refuse.
	Policy func() (p Policy, ok bool)
	// BeforeApply, when set, runs after an update was checked and before the
	// request for the root helper is written: the hub takes its pre-update
	// backup there (#651). The request file and the helper do not change (the
	// frozen update contract, docs/versioning.md). An error is logged and the
	// update goes on: the hub records its own failure (#383, an update is not
	// refused for want of a backup).
	BeforeApply func(ctx context.Context, version string) error
	// Enabled is false when the hub must not contact the release server.
	Enabled bool
	// CheckEvery is the interval fixed by the configuration file
	// (updates.check_every); 0 when the file does not set one, and then the
	// dashboard chooses (the file wins, ARCH-9).
	CheckEvery time.Duration
	// Now may be replaced in tests.
	Now func() time.Time
}

// persisted is the part of the state that survives a restart.
type persisted struct {
	CheckedAt time.Time `json:"checked_at"`
	// SucceededAt is the last check that got an answer from the release
	// server; CheckedAt moves on a failure too. Zero in a state saved before
	// this field: the next successful check sets it.
	SucceededAt time.Time `json:"succeeded_at,omitzero"`
	// FailingSince is the first of the checks that have failed in a row since
	// the last success; zero while checks succeed.
	FailingSince time.Time `json:"failing_since,omitzero"`
	CheckError   string    `json:"check_error,omitempty"`
	// Channel is the channel Latest was found on; a different channel makes it
	// stale.
	Channel Channel `json:"channel"`
	Latest  *Info   `json:"latest,omitempty"`

	// The signed release index (#263). IndexIssuedAt is the newest issue time
	// verified so far and survives every check, so an older index is refused
	// as a replay; Index is the one verified at the last check, and
	// IndexProblem and IndexDetail what that check found wrong.
	IndexIssuedAt time.Time  `json:"index_issued_at,omitzero"`
	Index         *IndexInfo `json:"index,omitempty"`
	IndexProblem  string     `json:"index_problem,omitempty"`
	IndexDetail   string     `json:"index_detail,omitempty"`
}

// Manager looks for new releases and keeps the newest one downloaded. It does
// not apply anything.
type Manager struct {
	opts    Options
	current Version
	release bool

	wake chan struct{}
	// resched asks Run to count the next check again, from now: the interval
	// was changed (#686). Unlike wake it does not start a check.
	resched chan struct{}
	wg      sync.WaitGroup

	mu        sync.Mutex
	base      context.Context
	state     persisted
	loaded    bool
	checking  bool
	staging   bool
	stageErr  string
	lastCheck time.Time

	// driftMu guards the last answer of Options.HostDrift. It is not mu:
	// Status runs with mu held.
	driftMu sync.Mutex
	drift   HostDrift
	driftAt time.Time

	statusSocket  string // why the hub has no local status socket (#338)
	trustFallback string // why the embedded Sigstore root is in use (#214)
}

// SetTrustFallback records why the hub verifies releases with the embedded
// Sigstore trusted root ("" once a current one was fetched), so that Status
// can say so (#214).
func (m *Manager) SetTrustFallback(reason string) {
	m.mu.Lock()
	m.trustFallback = reason
	m.mu.Unlock()
}

// SetStatusSocket records why the hub runs without its local status socket
// ("" when it has one), so that Status can say so (#338).
func (m *Manager) SetStatusSocket(problem string) {
	m.mu.Lock()
	m.statusSocket = problem
	m.mu.Unlock()
}

// New returns a Manager. Call Run to start the periodic checks.
func New(opts Options) *Manager {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	m := &Manager{opts: opts, wake: make(chan struct{}, 1), resched: make(chan struct{}, 1), base: context.Background()}
	m.current, m.release = ParseBuildVersion(opts.Version)
	return m
}

// Run checks for updates now and then until ctx ends. It returns at once when
// checks are off.
func (m *Manager) Run(ctx context.Context) {
	m.mu.Lock()
	m.base = ctx
	m.mu.Unlock()
	if m.opts.ApplyDir != "" {
		// systemd watches this directory; it is the hub's alone (0700).
		if err := os.MkdirAll(m.opts.ApplyDir, 0o700); err != nil {
			m.opts.Log.Warn("creating the directory for update requests", "err", err)
		}
	}
	// What the helper did while the hub was away (or restarting for it).
	m.syncApply(ctx)
	if !m.opts.Enabled {
		return
	}
	timer := time.NewTimer(m.firstDelay(ctx))
	defer timer.Stop()
	tick := time.NewTicker(autoTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-m.wake:
		case <-m.resched:
			// The interval changed: the next check is one interval after
			// the moment it was saved, not after the old schedule.
			m.mu.Lock()
			d := m.untilNext(ctx)
			m.mu.Unlock()
			timer.Reset(d)
			continue
		case <-tick.C:
			// Not a check: the window of the automatic mode may have opened.
			m.syncApply(ctx)
			m.automatic(ctx)
			continue
		}
		m.cycle(ctx)
		every, _ := m.checkEvery(ctx)
		timer.Reset(every + time.Duration(rand.Int64N(int64(every/10)+1)))
	}
}

// checkEvery is how often the hub asks the release server, and whether the
// configuration file fixes it. The file wins over what the dashboard saved
// (ARCH-9); without either the default is six hours (#686).
func (m *Manager) checkEvery(ctx context.Context) (every time.Duration, locked bool) {
	if m.opts.CheckEvery > 0 {
		return m.opts.CheckEvery, true
	}
	if v, ok, err := m.get(ctx, keyEvery); err == nil && ok {
		if n, err := strconv.Atoi(v); err == nil && validCheckEveryMinutes(n) {
			return time.Duration(n) * time.Minute, false
		}
	}
	return DefaultCheckEvery, false
}

// intervalBase is the moment the next check is counted from: the last check or
// the moment the interval was saved, whichever is later. Call it with m.mu held
// and the state loaded.
func (m *Manager) intervalBase(ctx context.Context) time.Time {
	base := m.state.CheckedAt
	if v, ok, err := m.get(ctx, keyFrom); err == nil && ok {
		if t, err := time.Parse(time.RFC3339, v); err == nil && t.After(base) {
			base = t
		}
	}
	return base
}

// untilNext is how long to wait for the next check: what is left of the
// interval since the base, and never less than firstCheckDelay. Call it with
// m.mu held and the state loaded.
func (m *Manager) untilNext(ctx context.Context) time.Duration {
	every, _ := m.checkEvery(ctx)
	if base := m.intervalBase(ctx); !base.IsZero() {
		if left := every - m.opts.Now().Sub(base); left > firstCheckDelay {
			return left
		}
	}
	return firstCheckDelay
}

// firstDelay waits out what is left of the interval since the last check, so a
// hub that restarts often does not ask the release server each time.
func (m *Manager) firstDelay(ctx context.Context) time.Duration {
	m.load(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.untilNext(ctx)
}

// cycle is one round of the background work: check, then download if the mode
// says so.
func (m *Manager) cycle(ctx context.Context) {
	if !m.release {
		return
	}
	st, err := m.check(ctx)
	if err != nil {
		if !errors.Is(err, ErrBusy) {
			m.opts.Log.Warn("checking for updates", "err", err)
		}
		return
	}
	if st.Mode == ModeManual || !st.UpdateAvailable {
		return
	}
	// check does not fill in the policy: ask the status, which does (#378).
	if full, err := m.Status(ctx); err == nil && full.PolicyRefusal != nil {
		m.opts.Log.Info("not downloading the update: this server's update policy does not allow it", "version", full.PolicyRefusal.Version, "reason", full.PolicyRefusal.Message)
		return
	}
	if st.Staged == nil || st.Staged.Version != st.Latest.Version {
		if err := m.download(ctx, SystemActor); err != nil && !errors.Is(err, ErrBusy) {
			m.opts.Log.Warn("downloading the update", "err", err)
			return
		}
	}
	m.automatic(ctx)
}

// automatic installs the downloaded release when the mode says so and the
// maintenance window is open. A version that already failed or was rolled
// back is left for an administrator.
func (m *Manager) automatic(ctx context.Context) {
	set, err := m.Settings(ctx)
	if err != nil || set.Mode != ModeAutomatic || m.opts.ApplyDir == "" || !set.InWindow(m.opts.Now()) {
		return
	}
	st, err := m.Status(ctx)
	if err != nil || !st.ApplyAvailable || st.Staged == nil {
		return
	}
	if last := st.LastApply; last != nil && last.Version == st.Staged.Version && last.Outcome != OutcomeApplied {
		return
	}
	// An update to a less stable level is never installed by itself: the
	// Updates page says so and asks an administrator (#487).
	if st.LowerLevel != nil {
		m.opts.Log.Info("not installing the update by itself: it moves to a less stable level and needs an administrator's confirmation", "from", st.LowerLevel.FromVersion, "to", st.LowerLevel.ToVersion)
		return
	}
	if _, err := m.Apply(ctx, SystemActor, ApplyOptions{}); err != nil && !errors.Is(err, ErrApplying) {
		m.opts.Log.Warn("installing the update", "err", err)
	}
}

// Close waits for a download in progress to end. Cancel the context given to
// Run first.
func (m *Manager) Close() { m.wg.Wait() }

// Settings returns the saved choices, with the defaults for what was never
// chosen: download mode (a new release is downloaded and checked, and waits
// for an administrator to install it), and the channel of the running build (a hub that runs
// a beta follows the beta channel, one that runs an alpha the alpha channel).
func (m *Manager) Settings(ctx context.Context) (Settings, error) {
	s := Settings{Mode: ModeDownload, Channel: Stable}
	if m.release {
		s.Channel = m.current.Channel()
	}
	if v, ok, err := m.get(ctx, keyMode); err != nil {
		return s, err
	} else if ok && validMode(Mode(v)) {
		s.Mode = Mode(v)
	}
	if v, ok, err := m.get(ctx, keyChannel); err != nil {
		return s, err
	} else if ok && Channel(v).Valid() {
		s.Channel = Channel(v)
	}
	var err error
	if s.WindowStart, _, err = m.get(ctx, keyWinFrom); err != nil {
		return s, err
	}
	if s.WindowEnd, _, err = m.get(ctx, keyWinTo); err != nil {
		return s, err
	}
	if s.WindowTimezone, _, err = m.get(ctx, keyWinTZ); err != nil {
		return s, err
	}
	every, _ := m.checkEvery(ctx)
	s.CheckEveryMinutes = int(every / time.Minute)
	return s, nil
}

// SetSettings saves the choices. Changing the channel makes the last answer
// stale, so a new check starts at once.
func (m *Manager) SetSettings(ctx context.Context, by string, s Settings) (Status, error) {
	s.WindowTimezone = strings.TrimSpace(s.WindowTimezone)
	if err := s.Validate(); err != nil {
		return Status{}, err
	}
	if s.Mode == ModeAutomatic && m.opts.ApplyDir == "" {
		return Status{}, ErrApplyDisabled
	}
	if s.Mode != ModeAutomatic && s.WindowStart == "" && s.WindowEnd == "" {
		// Keep the window the administrator chose before.
		if cur, err := m.Settings(ctx); err == nil {
			s.WindowStart, s.WindowEnd = cur.WindowStart, cur.WindowEnd
			if s.WindowTimezone == "" {
				s.WindowTimezone = cur.WindowTimezone
			}
		}
	}
	old, err := m.Settings(ctx)
	if err != nil {
		return Status{}, err
	}
	// The interval is written only when it changes: a save of the mode or the
	// channel must not pin the default, or the value of the file.
	newEvery := s.CheckEveryMinutes != 0 && s.CheckEveryMinutes != old.CheckEveryMinutes
	if _, locked := m.checkEvery(ctx); newEvery && locked {
		return Status{}, &settingsError{"update_interval_locked", "the interval is fixed by updates.check_every in the configuration file"}
	}
	if s.CheckEveryMinutes == 0 {
		s.CheckEveryMinutes = old.CheckEveryMinutes
	}
	if err := m.put(ctx, keyMode, string(s.Mode)); err != nil {
		return Status{}, err
	}
	if err := m.put(ctx, keyChannel, string(s.Channel)); err != nil {
		return Status{}, err
	}
	if err := m.put(ctx, keyWinFrom, s.WindowStart); err != nil {
		return Status{}, err
	}
	if err := m.put(ctx, keyWinTo, s.WindowEnd); err != nil {
		return Status{}, err
	}
	if err := m.put(ctx, keyWinTZ, s.WindowTimezone); err != nil {
		return Status{}, err
	}
	if newEvery {
		// The count starts now: one interval from this moment, and so on.
		if err := m.put(ctx, keyEvery, strconv.Itoa(s.CheckEveryMinutes)); err != nil {
			return Status{}, err
		}
		if err := m.put(ctx, keyFrom, m.opts.Now().UTC().Format(time.RFC3339)); err != nil {
			return Status{}, err
		}
	}
	if old != s {
		detail := fmt.Sprintf("mode %s, channel %s", s.Mode, s.Channel)
		if newEvery {
			detail += fmt.Sprintf(", check every %d min", s.CheckEveryMinutes)
		}
		actx := auth.WithCode(ctx, auth.CodeUpdateSettings, "mode", string(s.Mode), "channel", string(s.Channel))
		if s.Mode == ModeAutomatic {
			detail += fmt.Sprintf(", window %s-%s", s.WindowStart, s.WindowEnd)
			actx = auth.WithCode(ctx, auth.CodeUpdateSettingsWindow, "mode", string(s.Mode), "channel", string(s.Channel), "from", s.WindowStart, "to", s.WindowEnd)
			if s.WindowTimezone != "" {
				detail += " " + s.WindowTimezone
			}
		}
		m.audit(actx, by, EventSettings, "updates", detail)
	}
	if old.Channel != s.Channel {
		select {
		case m.wake <- struct{}{}:
		default:
		}
	} else if newEvery {
		select {
		case m.resched <- struct{}{}:
		default:
		}
	}
	return m.Status(ctx)
}

// Status reports the current state.
func (m *Manager) Status(ctx context.Context) (Status, error) {
	m.syncApply(ctx)
	m.syncRepair(ctx)
	set, err := m.Settings(ctx)
	if err != nil {
		return Status{}, err
	}
	m.load(ctx)

	m.mu.Lock()
	defer m.mu.Unlock()
	st := Status{
		CurrentVersion: m.opts.Version,
		ReleaseBuild:   m.release,
		ChecksEnabled:  m.opts.Enabled,
		Mode:           set.Mode,
		Channel:        set.Channel,
		WindowStart:    set.WindowStart,
		WindowEnd:      set.WindowEnd,
		WindowTimezone: set.WindowTimezone,
		Platform:       m.opts.GOOS + "/" + m.opts.GOARCH,
		CheckError:     m.state.CheckError,
		Checking:       m.checking,
		Downloading:    m.staging,
		DownloadError:  m.stageErr,
		StatusSocket:   m.statusSocket,
		TrustFallback:  m.trustFallback,
		Index:          m.state.Index,
		IndexProblem:   m.state.IndexProblem,
		IndexDetail:    m.state.IndexDetail,
	}
	if !m.state.CheckedAt.IsZero() {
		t := m.state.CheckedAt
		st.CheckedAt = &t
	}
	every, locked := m.checkEvery(ctx)
	st.CheckEveryMinutes, st.CheckEveryLocked = int(every/time.Minute), locked
	if st.ChecksEnabled && st.ReleaseBuild {
		if base := m.intervalBase(ctx); !base.IsZero() {
			next := base.Add(every)
			st.NextCheck = &next
		}
	}
	// An index that was fine at the last check can run out before the next.
	if st.Index != nil && st.IndexProblem == "" && !m.opts.Now().Before(st.Index.Expires) {
		st.IndexProblem, st.IndexDetail = IndexExpired, st.Index.Expires.UTC().Format(time.RFC3339)
	}
	succeeded := m.state.SucceededAt
	if succeeded.IsZero() && m.state.CheckError == "" {
		// A state saved before SucceededAt existed: its last check worked.
		succeeded = m.state.CheckedAt
	}
	if !succeeded.IsZero() {
		t := succeeded
		st.SucceededAt = &t
	}
	// A hub that has tried for days and never got an answer is as uninformed
	// as one whose last answer is days old; one that never tried yet is not.
	if m.opts.Enabled && st.ReleaseBuild {
		since := succeeded
		if since.IsZero() {
			since = m.state.FailingSince
		}
		st.CheckStale = !since.IsZero() && m.opts.Now().Sub(since) > StaleAfterFor(every)
	}
	// An answer found on another channel says nothing about this one.
	if m.state.Latest != nil && m.state.Channel == set.Channel {
		latest := *m.state.Latest
		if latest.Channel == "" { // saved by a version without channels
			if v, err := ParseVersion(latest.Version); err == nil {
				latest.Channel = v.Channel()
			}
		}
		st.Latest = &latest
		st.UpdateAvailable = m.newer(*m.state.Latest)
	}
	if m.opts.Stager != nil {
		if staged, ok := m.opts.Stager.Current(); ok && (!m.release || m.newer(Info{Version: staged.Version})) {
			st.Staged = &staged
		}
	}
	m.applyStatus(&st)
	st.LowerLevel = m.lowerLevel(st)
	st.PolicyRefusal = m.policyRefusal(st)
	st.Host = m.hostDrift()
	if st.Host != nil && st.Host.ApplyBlocked != "" && st.ApplyEnabled {
		st.ApplyBlocked = st.Host.ApplyBlocked
		st.ApplyAvailable = false
	}
	return st, nil
}

// lowerLevel says whether the release an installation would put on the hub
// (the staged one, or else the newest on the channel if it is newer than the
// hub) is of a less stable level than the hub's current one.
func (m *Manager) lowerLevel(st Status) *LowerLevel {
	if !m.release {
		return nil
	}
	target := ""
	switch {
	case st.Staged != nil:
		target = st.Staged.Version
	case st.UpdateAvailable && st.Latest != nil:
		target = st.Latest.Version
	}
	if target == "" {
		return nil
	}
	tv, err := ParseVersion(target)
	if err != nil || !LowersLevel(m.current, tv) {
		return nil
	}
	return &LowerLevel{FromVersion: m.current.String(), FromLevel: m.current.Channel(), ToVersion: tv.String(), ToLevel: tv.Channel()}
}

// policyRefusal says whether the policy, if the hub can read it, forbids the
// release an installation would put on the hub (see LowerLevel for which one).
// Only when installing from the dashboard is on: otherwise nothing is installed
// by this hub and the policy is not its concern.
func (m *Manager) policyRefusal(st Status) *PolicyRefusal {
	if !m.release || m.opts.Policy == nil || m.opts.ApplyDir == "" {
		return nil
	}
	target := ""
	switch {
	case st.Staged != nil:
		target = st.Staged.Version
	case st.UpdateAvailable && st.Latest != nil:
		target = st.Latest.Version
	}
	if target == "" {
		return nil
	}
	tv, err := ParseVersion(target)
	if err != nil {
		return nil
	}
	p, ok := m.opts.Policy()
	if !ok {
		return nil
	}
	err = p.Check(tv)
	var ce *codedError
	if err == nil || !errors.As(err, &ce) {
		return nil
	}
	return &PolicyRefusal{Version: tv.String(), Code: ce.code, Args: ce.args, Message: err.Error()}
}

// newer reports whether the release is newer than this build. A build that is
// not a release is never behind.
func (m *Manager) newer(r Info) bool {
	if !m.release {
		return false
	}
	v, err := ParseVersion(r.Version)
	return err == nil && v.Compare(m.current) > 0
}

// Check asks the release server now, for an administrator who pressed the
// button. It refuses to do so more than once in a short while.
func (m *Manager) Check(ctx context.Context) (Status, error) {
	if !m.opts.Enabled {
		return Status{}, ErrChecksOff
	}
	m.mu.Lock()
	if !m.lastCheck.IsZero() && m.opts.Now().Sub(m.lastCheck) < minCheckGap {
		m.mu.Unlock()
		return Status{}, ErrTooSoon
	}
	m.mu.Unlock()
	// A check asked for from the dashboard runs to its end even when the
	// browser stops waiting (a reload, another page): otherwise its request
	// would be cancelled half way and nothing learnt. check has its own time
	// limit (checkTimeout).
	st, err := m.check(context.WithoutCancel(ctx))
	if err != nil {
		return Status{}, err
	}
	return st, nil
}

// errCheckFailed wraps a failure to get an answer from the release server, so
// the API can tell it from a failure of the hub.
type errCheckFailed struct{ err error }

func (e errCheckFailed) Error() string { return e.err.Error() }
func (e errCheckFailed) Unwrap() error { return e.err }

// IsUpstream reports whether err is a failure of the release server or of the
// way to it, not of the hub.
func IsUpstream(err error) bool {
	var e errCheckFailed
	return errors.As(err, &e)
}

func (m *Manager) check(ctx context.Context) (Status, error) {
	m.mu.Lock()
	if m.checking {
		m.mu.Unlock()
		return Status{}, ErrBusy
	}
	m.checking = true
	m.lastCheck = m.opts.Now()
	m.mu.Unlock()

	set, serr := m.Settings(ctx)
	var releases []Release
	var err error
	var index indexResult
	if serr == nil {
		cctx, cancel := context.WithTimeout(ctx, checkTimeout)
		releases, err = m.opts.Source.Releases(cctx)
		if err == nil && m.opts.Verifier != nil {
			m.mu.Lock()
			seen := m.state.IndexIssuedAt
			m.mu.Unlock()
			index = m.checkIndex(cctx, releases, set.Channel, seen)
		}
		cancel()
	}

	m.mu.Lock()
	m.checking = false
	switch {
	case serr != nil:
		m.mu.Unlock()
		return Status{}, serr
	case err != nil && ctx.Err() != nil:
		// The caller went away (the hub is stopping): the release server did
		// not fail, so nothing is recorded and the last result stays.
		m.mu.Unlock()
		return Status{}, ctx.Err()
	case err != nil:
		// Keep what the last good check found; only the error is new.
		m.state.CheckError = err.Error()
		m.state.CheckedAt = m.opts.Now().UTC()
		if m.state.FailingSince.IsZero() {
			m.state.FailingSince = m.state.CheckedAt
		}
	default:
		now := m.opts.Now().UTC()
		m.state = persisted{CheckedAt: now, SucceededAt: now, Channel: set.Channel,
			IndexIssuedAt: index.issuedAt, Index: index.info, IndexProblem: index.problem, IndexDetail: index.detail}
		if best, ok := Latest(releases, set.Channel); ok {
			m.state.Latest = infoOf(best)
		}
	}
	snapshot := m.state
	m.mu.Unlock()

	if perr := m.saveState(ctx, snapshot); perr != nil {
		m.opts.Log.Warn("saving the update state", "err", perr)
	}
	if err != nil {
		return Status{}, errCheckFailed{err}
	}
	return m.Status(ctx)
}

// Download starts downloading the newest release on the channel in the
// background and returns at once; Status shows the progress. The download is
// checked against the release's checksums before it is kept.
func (m *Manager) Download(ctx context.Context, by string) (Status, error) {
	if !m.opts.Enabled {
		return Status{}, ErrChecksOff
	}
	if !m.release {
		return Status{}, ErrNotReleaseBuild
	}
	st, err := m.Status(ctx)
	if err != nil {
		return Status{}, err
	}
	if !st.UpdateAvailable {
		return Status{}, ErrNothingToFetch
	}
	if st.PolicyRefusal != nil {
		return Status{}, &PolicyError{*st.PolicyRefusal}
	}

	m.mu.Lock()
	if m.staging {
		m.mu.Unlock()
		return Status{}, ErrBusy
	}
	m.staging = true
	m.stageErr = ""
	base := m.base
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		// stage records the error in m.stageErr, which Status reports.
		_ = m.stage(base, by)
	}()
	return m.Status(ctx)
}

// download stages the latest release and waits for it; the background cycle
// uses it.
func (m *Manager) download(ctx context.Context, by string) error {
	m.mu.Lock()
	if m.staging {
		m.mu.Unlock()
		return ErrBusy
	}
	m.staging = true
	m.stageErr = ""
	m.mu.Unlock()
	return m.stage(ctx, by)
}

// stage downloads the release (the caller has set m.staging) and records the
// outcome. It clears m.staging.
func (m *Manager) stage(ctx context.Context, by string) error {
	err := m.doStage(ctx, by)
	m.mu.Lock()
	m.staging = false
	if err != nil {
		m.stageErr = err.Error()
	}
	m.mu.Unlock()
	return err
}

func (m *Manager) doStage(ctx context.Context, by string) error {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	set, err := m.Settings(ctx)
	if err != nil {
		return err
	}
	// The list is asked again (a cheap conditional request) for the asset
	// addresses, which are not kept between checks.
	releases, err := m.opts.Source.Releases(ctx)
	if err != nil {
		return m.failed(ctx, by, "", err)
	}
	best, ok := Latest(releases, set.Channel)
	if !ok || best.Version.Compare(m.current) <= 0 {
		return ErrNothingToFetch
	}
	staged, err := m.opts.Stager.Stage(ctx, best, m.opts.GOOS, m.opts.GOARCH)
	if err != nil {
		return m.failed(ctx, by, best.Version.String(), err)
	}
	m.audit(auth.WithCode(ctx, auth.CodeDownloaded, "archive", staged.Archive, "sha256", staged.SHA256, "verified", staged.Verified), by, EventDownloaded, staged.Version, fmt.Sprintf("%s, sha256 %s, verified by %s", staged.Archive, staged.SHA256, staged.Verified))
	m.opts.Log.Info("update downloaded", "version", staged.Version, "verified", staged.Verified)
	return nil
}

func (m *Manager) failed(ctx context.Context, by, version string, err error) error {
	m.audit(auth.WithCode(ctx, auth.CodeDownloadFailed, "error", err.Error()), by, EventDownloadFailed, version, err.Error())
	return err
}

func (m *Manager) audit(ctx context.Context, actor, event, target, detail string) {
	if m.opts.Audit != nil {
		m.opts.Audit.Record(ctx, actor, event, target, detail)
	}
}

// State in the database (the settings table).

func (m *Manager) get(ctx context.Context, key string) (string, bool, error) {
	var v string
	rd := m.opts.ReadDB
	if rd == nil {
		rd = m.opts.DB
	}
	err := rd.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

func (m *Manager) put(ctx context.Context, key, value string) error {
	tx, err := m.opts.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{}, "settings", map[string]any{"key": key}); err != nil {
		return err
	}
	return tx.Commit()
}

// load reads the saved state once.
func (m *Manager) load(ctx context.Context) {
	m.mu.Lock()
	done := m.loaded
	m.mu.Unlock()
	if done {
		return
	}
	var p persisted
	if v, ok, err := m.get(ctx, keyState); err == nil && ok {
		_ = json.Unmarshal([]byte(v), &p) // a damaged value only means "never checked"
	}
	m.mu.Lock()
	if !m.loaded {
		m.state, m.loaded = p, true
	}
	m.mu.Unlock()
}

func (m *Manager) saveState(ctx context.Context, p persisted) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return m.put(ctx, keyState, string(data))
}

// applyStatus fills in what concerns installing. The caller holds m.mu.
func (m *Manager) applyStatus(st *Status) {
	st.Postgres = m.opts.Postgres
	if m.opts.ApplyDir == "" {
		return
	}
	st.ApplyEnabled = true
	if req, ok := ReadRequest(m.opts.ApplyDir); ok && req.Action == ActionHostRepair {
		st.HostRepairing = true
	} else if ok {
		st.Applying = true
		st.ApplyStalled = m.opts.Now().Sub(req.RequestedAt) > applyStall
	}
	if r, ok := ReadHostRepair(m.opts.ApplyDir); ok {
		st.HostRepair = &r
		if r.State == RepairQueued && m.opts.Now().Sub(r.At) < installingMax {
			st.HostRepairing = true
		}
	}
	if res, ok := ReadResult(m.opts.ApplyDir); ok {
		if res.Outcome == OutcomeInstalling {
			if m.opts.Now().Sub(res.At) < installingMax {
				st.Applying = true
			}
		} else {
			if res.Policy() { // a result an older helper wrote has only the code
				res.Refused = RefusedPolicy
			}
			st.LastApply = &res
		}
	}
	st.ApplyAvailable = !st.Applying && st.Staged != nil && st.Staged.Verified == VerifiedSignature
}

// HubUpdating reports whether an update of this hub has been asked for and is
// not finished: the request waits for the helper, or the helper is installing,
// restarting the hub or watching the new version's health (it writes the
// outcome only after that, so until then the result still says "installing").
// It reads the two files of the helper's directory and nothing else, so it is
// cheap and never waits for the database. A repair of the host is not an
// update of the version and does not count. False when installing from the
// dashboard is off (#823).
func (m *Manager) HubUpdating() bool {
	if m.opts.ApplyDir == "" {
		return false
	}
	if req, ok := ReadRequest(m.opts.ApplyDir); ok && req.Action != ActionHostRepair {
		return true
	}
	res, ok := ReadResult(m.opts.ApplyDir)
	return ok && res.Outcome == OutcomeInstalling && m.opts.Now().Sub(res.At) < installingMax
}

// Apply asks the helper that runs as root to install the downloaded release,
// and returns at once. The hub restarts when the helper replaces it; the
// outcome is in Status afterwards, and in the audit log.
//
// An update that moves to a less stable level (stable to beta or alpha, beta
// to alpha) is refused with a *LowerLevelError unless opts.ConfirmLowerLevel is
// set, and the confirmation is recorded in the audit log (#487).
func (m *Manager) Apply(ctx context.Context, by string, opts ApplyOptions) (Status, error) {
	if m.opts.ApplyDir == "" {
		return Status{}, ErrApplyDisabled
	}
	st, err := m.Status(ctx)
	if err != nil {
		return Status{}, err
	}
	switch {
	case st.Applying:
		return Status{}, ErrApplying
	case st.HostRepairing:
		// One request file: an update must not replace a repair waiting in it.
		return Status{}, ErrRepairBusy
	case st.ApplyBlocked != "":
		return Status{}, &ApplyBlockedError{Reason: st.ApplyBlocked}
	case st.Staged == nil:
		return Status{}, ErrNothingToApply
	case st.Staged.Verified != VerifiedSignature:
		return Status{}, ErrNotVerified
	}
	if err := m.opts.Stager.Verify(*st.Staged); err != nil {
		return Status{}, err
	}
	// The policy is checked before anything is asked of the helper (#378).
	if st.PolicyRefusal != nil {
		return Status{}, &PolicyError{*st.PolicyRefusal}
	}
	low := st.LowerLevel
	if low != nil && !opts.ConfirmLowerLevel {
		return Status{}, &LowerLevelError{*low}
	}
	if err := os.MkdirAll(m.opts.ApplyDir, 0o700); err != nil {
		return Status{}, err
	}
	if m.opts.BeforeApply != nil {
		if err := m.opts.BeforeApply(ctx, st.Staged.Version); err != nil {
			m.opts.Log.Warn("the step before the update failed; the update goes on", "version", st.Staged.Version, "err", err)
		}
	}
	req := ApplyRequest{Version: st.Staged.Version, RequestedBy: by, RequestedAt: m.opts.Now().UTC()}
	if sock := m.helperSocket(); roothelper.Available(sock) {
		resp, err := roothelper.NewClient(sock).Call(ctx, OpUpdateApply, req.Version, UpdateHelperArgs{
			Role:        "hub",
			RequestedBy: by,
		})
		if err != nil {
			return Status{}, err
		}
		if !resp.OK {
			return Status{}, fmt.Errorf("%s: %s", resp.Code, resp.Message)
		}
	} else if err := WriteRequest(m.opts.ApplyDir, req); err != nil {
		return Status{}, err
	}
	if low != nil {
		m.audit(auth.WithCode(ctx, auth.CodeLowerLevel, "from_level", string(low.FromLevel), "from_version", low.FromVersion, "to_level", string(low.ToLevel), "to_version", low.ToVersion), by, EventLowerLevelConfirmed, req.Version, fmt.Sprintf("from %s %s to %s %s", low.FromLevel, low.FromVersion, low.ToLevel, low.ToVersion))
		m.opts.Log.Warn("update to a less stable level confirmed", "from", low.FromVersion, "to", low.ToVersion, "by", by)
	}
	m.audit(auth.WithCode(ctx, auth.CodeFromVersion, "version", m.opts.Version), by, EventApplyRequested, req.Version, fmt.Sprintf("from %s", m.opts.Version))
	m.opts.Log.Info("update requested", "version", req.Version, "by", by)
	return m.Status(ctx)
}

func (m *Manager) helperSocket() string {
	if m.opts.HelperSocket != "" {
		return m.opts.HelperSocket
	}
	return roothelper.DefaultSocketPath
}

// syncApply records the helper's result in the audit log once, and forgets the
// downloaded release when it was installed.
func (m *Manager) syncApply(ctx context.Context) {
	if m.opts.ApplyDir == "" {
		return
	}
	res, ok := ReadResult(m.opts.ApplyDir)
	if !ok || res.Outcome == OutcomeInstalling {
		return
	}
	at := res.At.UTC().Format(time.RFC3339Nano)
	if v, ok, err := m.get(ctx, keyReported); err != nil || (ok && v == at) {
		return
	}
	if err := m.put(ctx, keyReported, at); err != nil {
		return
	}
	event := map[string]string{OutcomeApplied: EventApplied, OutcomeRolledBack: EventRolledBack, OutcomeFailed: EventApplyFailed}[res.Outcome]
	if event == "" {
		return
	}
	actor := res.RequestedBy
	if actor == "" {
		actor = SystemActor
	}
	detail := "from " + res.From
	if res.Message != "" {
		detail += ": " + res.Message
		kv := []string{"version", res.From, "message", res.Message}
		if res.Code != "" {
			// The dashboard shows the helper's message from its own catalog
			// (updates.applyMsg.<code>): the code and arguments go along, the
			// arguments with the prefix "a_" (#372).
			kv = append(kv, "apply_code", res.Code)
			for k, v := range res.Args {
				kv = append(kv, "a_"+k, v)
			}
		}
		ctx = auth.WithCode(ctx, auth.CodeFromVersionMessage, kv...)
	} else {
		ctx = auth.WithCode(ctx, auth.CodeFromVersion, "version", res.From)
	}
	m.audit(ctx, actor, event, res.Version, detail)
}

// EnsureRelease makes sure the cache holds the release of this very version,
// signature checked, with the archive of every platform given, so the hub can
// serve it to the agents it manages. It downloads what is missing.
func (m *Manager) EnsureRelease(ctx context.Context, version string, plats []Platform) error {
	if len(plats) == 0 {
		return nil
	}
	if m.opts.Stager.HasArchives(version, plats...) {
		return nil
	}
	if !m.opts.Enabled {
		return fmt.Errorf("version %s is not in the cache for those servers and %w", version, ErrChecksOff)
	}
	want, err := ParseVersion(version)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	releases, err := m.opts.Source.Releases(ctx)
	if err != nil {
		return errCheckFailed{err}
	}
	for _, rel := range releases {
		if rel.Version.Compare(want) != 0 {
			continue
		}
		if _, err := m.opts.Stager.StagePlatforms(ctx, rel, plats...); err != nil {
			return errCheckFailed{err}
		}
		return nil
	}
	return errCheckFailed{fmt.Errorf("the release server lists no release %s", version)}
}

// Files serves the cached release to the agents.
func (m *Manager) Files() *Stager { return m.opts.Stager }
