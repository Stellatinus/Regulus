package update

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// levelCases is every pair of levels, with the version each side uses. A
// release candidate is beta level.
var levelCases = []struct {
	name            string
	current, target string
	lowers          bool
}{
	{"stable to stable", "1.1.2", "1.1.3", false},
	{"beta to beta", "1.1.3-beta.1", "1.1.3-beta.2", false},
	{"alpha to alpha", "1.1.3-alpha.1", "1.1.3-alpha.2", false},
	{"beta to stable", "1.1.3-beta.2", "1.1.3", false},
	{"alpha to stable", "1.1.3-alpha.2", "1.1.3", false},
	{"alpha to beta", "1.1.3-alpha.2", "1.1.3-beta.1", false},
	{"stable to beta", "1.1.2", "1.1.3-beta.1", true},
	{"stable to alpha", "1.1.2", "1.1.3-alpha.1", true},
	{"beta to alpha", "1.1.3-beta.1", "1.1.4-alpha.1", true},
	{"stable to a release candidate", "1.1.2", "1.1.3-rc.1", true},
	{"release candidate to beta", "1.1.3-rc.1", "1.1.4-beta.1", false},
	{"release candidate to alpha", "1.1.3-rc.1", "1.1.4-alpha.1", true},
	{"beta to a release candidate", "1.1.3-beta.2", "1.1.3-rc.1", false},
}

func TestLowersLevelForEveryPairOfLevels(t *testing.T) {
	for _, c := range levelCases {
		t.Run(c.name, func(t *testing.T) {
			cur, err1 := ParseVersion(c.current)
			tgt, err2 := ParseVersion(c.target)
			if err1 != nil || err2 != nil {
				t.Fatal(err1, err2)
			}
			if got := LowersLevel(cur, tgt); got != c.lowers {
				t.Errorf("LowersLevel(%s, %s) = %v, want %v", c.current, c.target, got, c.lowers)
			}
		})
	}
}

// newLevelRig is a hub at `current` that follows the channel of `offered` and
// has downloaded it.
func newLevelRig(t *testing.T, current, offered string, mode Mode) *rig {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "update-apply")
	r := newRig(t, current, offered, func(o *Options) {
		o.ApplyDir = dir
		o.Stager.Verifier = &fakeVerifier{}
	})
	v, _ := ParseVersion(offered)
	set := Settings{Mode: mode, Channel: v.Channel()}
	if mode == ModeAutomatic {
		set.WindowStart, set.WindowEnd = "03:00", "05:00"
	}
	if _, err := r.m.SetSettings(t.Context(), "admin", set); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.Download(t.Context(), "admin"); err != nil {
		t.Fatal(err)
	}
	r.waitStaged(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestStatusAndApplyKnowWhenAnUpdateLowersTheLevel(t *testing.T) {
	for _, c := range levelCases {
		t.Run(c.name, func(t *testing.T) {
			r := newLevelRig(t, c.current, c.target, ModeDownload)
			st := r.status(t)
			if (st.LowerLevel != nil) != c.lowers {
				t.Fatalf("lower_level = %+v, want set: %v", st.LowerLevel, c.lowers)
			}
			if c.lowers {
				if st.LowerLevel.FromVersion != c.current || st.LowerLevel.ToVersion != c.target || st.LowerLevel.FromLevel == st.LowerLevel.ToLevel {
					t.Errorf("lower_level = %+v", st.LowerLevel)
				}
				// Refused without the confirmation, nothing left for the helper.
				_, err := r.m.Apply(t.Context(), "admin", ApplyOptions{})
				var lle *LowerLevelError
				if !errors.Is(err, ErrLowerLevelUnconfirmed) || !errors.As(err, &lle) || lle.ToVersion != c.target || lle.Code() != CodeLowerLevel {
					t.Fatalf("Apply without a confirmation: %v", err)
				}
				if _, ok := ReadRequest(r.m.opts.ApplyDir); ok {
					t.Fatal("a request was left for the helper without the confirmation")
				}
				if hasActor(r.audit, EventLowerLevelConfirmed, "admin") {
					t.Error("a refused update was audited as confirmed")
				}
			}
			if _, err := r.m.Apply(t.Context(), "admin", ApplyOptions{ConfirmLowerLevel: c.lowers}); err != nil {
				t.Fatalf("Apply: %v", err)
			}
			if req, ok := ReadRequest(r.m.opts.ApplyDir); !ok || req.Version != c.target {
				t.Fatalf("request = %+v, %v", req, ok)
			}
			if got := hasActor(r.audit, EventLowerLevelConfirmed, "admin"); got != c.lowers {
				t.Errorf("audit entry of the confirmation: %v, want %v (%+v)", got, c.lowers, r.audit.events)
			}
		})
	}
}

// The automatic mode never lowers the level by itself: it reports, and an
// update to the same or a higher level still installs as before.
func TestAutomaticModeNeverLowersTheLevel(t *testing.T) {
	for _, c := range levelCases {
		t.Run(c.name, func(t *testing.T) {
			r := newLevelRig(t, c.current, c.target, ModeAutomatic)
			*r.clock = time.Date(2026, 10, 26, 3, 10, 0, 0, time.UTC)
			r.m.automatic(t.Context())
			_, installed := ReadRequest(r.m.opts.ApplyDir)
			if installed == c.lowers {
				t.Errorf("installed by itself: %v, an update that lowers the level: %v", installed, c.lowers)
			}
			if c.lowers && r.status(t).LowerLevel == nil {
				t.Error("the status does not report the update that was held back")
			}
		})
	}
}
