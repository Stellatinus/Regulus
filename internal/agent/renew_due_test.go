package agent

import (
	"crypto/x509"
	"net/url"
	"testing"
	"time"
)

// renewalDue is #322: a certificate with no kind is renewed at once, a
// certificate with a kind only in its last RenewBefore.
func TestALegacyCertificateIsDueForRenewalAtOnce(t *testing.T) {
	now := time.Now()
	fresh := now.Add(5 * 365 * 24 * time.Hour)
	kind := []*url.URL{{Scheme: "regulus", Opaque: "agent:agent-1"}}
	tests := []struct {
		name string
		cert *x509.Certificate
		want bool
	}{
		{"legacy with years left", &x509.Certificate{NotAfter: fresh}, true},
		{"kind with years left", &x509.Certificate{NotAfter: fresh, URIs: kind}, false},
		{"kind in its last year", &x509.Certificate{NotAfter: now.Add(RenewBefore - time.Hour), URIs: kind}, true},
		{"legacy in its last year", &x509.Certificate{NotAfter: now.Add(time.Hour)}, true},
	}
	for _, tc := range tests {
		if got := renewalDue(tc.cert, now); got != tc.want {
			t.Errorf("%s: renewalDue = %v, want %v", tc.name, got, tc.want)
		}
	}
}
