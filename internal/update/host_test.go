package update

import (
	"path/filepath"
	"testing"
	"time"
)

// An update from the dashboard replaces only the executable, so the status
// carries what it left behind (#254): units that differ from, or are missing
// against, this version's. The answer is kept a short while, and nothing is
// asked when installing from the dashboard is off or the build is not a release.
func TestStatusReportsWhatTheHostLacks(t *testing.T) {
	calls := 0
	drift := HostDrift{Differ: []string{"regulus.service"}, Missing: []string{"regulus-update-recover.service"}}
	r := newRig(t, "0.2.0", "", func(o *Options) {
		o.ApplyDir = filepath.Join(t.TempDir(), "update-apply")
		o.HostDrift = func() HostDrift { calls++; return drift }
	})
	st := r.status(t)
	if st.Host == nil || len(st.Host.Differ) != 1 || st.Host.Differ[0] != "regulus.service" || len(st.Host.Missing) != 1 {
		t.Fatalf("host = %+v", st.Host)
	}
	r.status(t)
	if calls != 1 {
		t.Errorf("the units were looked at %d times within a few seconds, want once", calls)
	}
	// Later, and after the administrator refreshed the units: nothing to tell.
	drift = HostDrift{}
	*r.clock = r.clock.Add(hostDriftEvery + time.Second)
	if st := r.status(t); st.Host != nil || calls != 2 {
		t.Errorf("after the units were refreshed: host = %+v, calls = %d", st.Host, calls)
	}
}

func TestStatusAsksAboutUnitsOnlyWhenTheyMatter(t *testing.T) {
	ask := func(o *Options) {
		o.HostDrift = func() HostDrift { return HostDrift{Differ: []string{"regulus.service"}} }
	}
	// Installing from the dashboard is off: no update leaves anything behind.
	if st := newRig(t, "0.2.0", "", ask).status(t); st.Host != nil {
		t.Errorf("no apply directory, host = %+v", st.Host)
	}
	// A build that is not a release.
	r := newRig(t, "dev", "", ask, func(o *Options) { o.ApplyDir = filepath.Join(t.TempDir(), "update-apply") })
	if st := r.status(t); st.Host != nil {
		t.Errorf("development build, host = %+v", st.Host)
	}
}
