package update

import (
	"errors"
	"testing"
)

// A data_dir the helper's path unit does not watch (#378): Install is off and
// says why, and a request is refused before it is left where nothing looks.
func TestApplyIsBlockedWhenTheHelperDoesNotWatchTheDataDir(t *testing.T) {
	r := newApplyRig(t, func(o *Options) {
		o.HostDrift = func() HostDrift {
			return HostDrift{
				Items:        []HostItem{{ID: "setting:data_dir", Kind: "setting", Name: "data_dir", Status: "missing"}},
				ApplyBlocked: ApplyBlockedDataDir,
			}
		}
	})
	st := r.status(t)
	if st.ApplyBlocked != ApplyBlockedDataDir || st.ApplyAvailable || !st.ApplyEnabled {
		t.Fatalf("status = blocked %q, available %v, enabled %v", st.ApplyBlocked, st.ApplyAvailable, st.ApplyEnabled)
	}
	_, err := r.m.Apply(t.Context(), "admin", ApplyOptions{})
	var be *ApplyBlockedError
	if !errors.Is(err, ErrApplyBlocked) || !errors.As(err, &be) || be.Code() != CodeApplyBlocked || be.Args()["reason"] != "data_dir" {
		t.Fatalf("apply error = %v", err)
	}
	if _, found := ReadRequest(r.m.opts.ApplyDir); found {
		t.Error("a request was left for a helper that does not watch it")
	}
}

func TestApplyIsNotBlockedWithoutTheReason(t *testing.T) {
	r := newApplyRig(t, func(o *Options) {
		o.HostDrift = func() HostDrift { return HostDrift{Missing: []string{"regulus-apps.path"}} }
	})
	if st := r.status(t); st.ApplyBlocked != "" || !st.ApplyAvailable {
		t.Fatalf("status = blocked %q, available %v", st.ApplyBlocked, st.ApplyAvailable)
	}
}
