package update

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// The policy as the hub reads it (#378): a version it forbids is neither
// downloaded nor asked of the helper, and the status says why.

func ptr(v uint64) *uint64 { return &v }

// policyRig is a hub at 0.9.0 offered `offered`, with a policy that can be
// changed while it runs.
func policyRig(t *testing.T, offered string, p *Policy, ok *bool) *rig {
	t.Helper()
	current := "0.9.0"
	if strings.Contains(offered, "beta") {
		current = "0.9.0-beta.1" // a hub on the beta channel
	}
	return newRig(t, current, offered, func(o *Options) {
		o.ApplyDir = filepath.Join(o.Stager.Dir, "..", "apply")
		o.Stager.Verifier = &fakeVerifier{}
		o.Policy = func() (Policy, bool) { return *p, *ok }
	})
}

func TestPolicyRefusalStopsTheDownloadAndSaysWhy(t *testing.T) {
	p, ok := Policy{MaxChannel: Stable}, true
	r := policyRig(t, "0.9.0-beta.2", &p, &ok)
	if _, err := r.m.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	st := r.status(t)
	if st.PolicyRefusal == nil || st.PolicyRefusal.Code != ApplyPolicyChannel || st.PolicyRefusal.Args["max"] != "stable" || st.PolicyRefusal.Version != "0.9.0-beta.2" {
		t.Fatalf("policy refusal = %+v", st.PolicyRefusal)
	}
	_, err := r.m.Download(t.Context(), "admin")
	var pe *PolicyError
	if !errors.Is(err, ErrPolicyRefused) || !errors.As(err, &pe) || pe.Code() != "update_policy_channel" || pe.Args()["channel"] != "beta" {
		t.Fatalf("download error = %v", err)
	}
	// The background round downloads nothing either.
	r.m.cycle(t.Context())
	if st := r.status(t); st.Staged != nil || st.Downloading {
		t.Errorf("a version the policy forbids was downloaded: %+v", st)
	}
}

func TestPolicyRefusalStopsTheRequest(t *testing.T) {
	p, ok := Policy{}, true
	r := policyRig(t, "1.0.0", &p, &ok)
	if _, err := r.m.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.Download(t.Context(), "admin"); err != nil {
		t.Fatal(err)
	}
	if st := r.waitStaged(t); st.Staged == nil || st.PolicyRefusal != nil {
		t.Fatalf("status = %+v", st)
	}
	// The administrator tightens the policy after the download.
	p = Policy{MaxMajor: ptr(0)}
	if st := r.status(t); st.PolicyRefusal == nil || st.PolicyRefusal.Code != ApplyPolicyMajor || st.ApplyAvailable != true {
		t.Fatalf("status = %+v", st.PolicyRefusal)
	}
	_, err := r.m.Apply(t.Context(), "admin", ApplyOptions{})
	var pe *PolicyError
	if !errors.Is(err, ErrPolicyRefused) || !errors.As(err, &pe) || pe.Code() != "update_policy_major" {
		t.Fatalf("apply error = %v", err)
	}
	if _, found := ReadRequest(r.m.opts.ApplyDir); found {
		t.Error("a request was left for the helper")
	}
}

// A policy the hub cannot read is not judged by the hub: the helper decides.
func TestUnreadablePolicyIsLeftToTheHelper(t *testing.T) {
	p, ok := Policy{MaxMajor: ptr(0)}, false
	r := policyRig(t, "1.0.0", &p, &ok)
	if _, err := r.m.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st := r.status(t); st.PolicyRefusal != nil {
		t.Errorf("the hub judged a policy it cannot read: %+v", st.PolicyRefusal)
	}
	if _, err := r.m.Download(t.Context(), "admin"); err != nil {
		t.Errorf("download: %v", err)
	}
}

func TestAPolicyRefusalOfTheHelperIsMarked(t *testing.T) {
	var res ApplyResult
	res.setMessage(coded(errors.New("no"), ApplyPolicyMajor, "version", "1.0.0", "max", "0"))
	if res.Refused != RefusedPolicy || !res.Policy() {
		t.Errorf("result = %+v", res)
	}
	// A result an older helper wrote has the code and no marker.
	if !(ApplyResult{Code: ApplyPolicyChannel}).Policy() || (ApplyResult{Code: ApplyFetchFailed}).Policy() {
		t.Error("Policy() does not follow the code")
	}
	var other ApplyResult
	other.setMessage(coded(errors.New("x"), ApplyFetchFailed))
	if other.Refused != "" {
		t.Errorf("a failure was marked as a refusal: %+v", other)
	}
}
