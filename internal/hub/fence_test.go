package hub

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/CodexCircle/Regulus/internal/pki"
)

// announce signs an announcement with a hub certificate of ca.
func announce(t *testing.T, ca *pki.CA, term uint64, hubID string, addresses ...string) *pki.SignedHubAnnouncement {
	t.Helper()
	cert, err := ca.ServerCertificate(time.Now(), "new.example.org")
	if err != nil {
		t.Fatal(err)
	}
	signed, err := pki.SignHubAnnouncement(pki.HubAnnouncement{Term: term, HubID: hubID, Addresses: addresses},
		cert.PrivateKey.(*ecdsa.PrivateKey), cert.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func TestFencedHubRedirectsOnlyToTheAnnouncedAddress(t *testing.T) {
	t.Parallel()
	const dashboard = "https://new.example.org:8443"
	h := idleHub(t)
	handler := NewHandler(Deps{UI: fstest.MapFS{"index.html": {Data: []byte("page")}}, Fence: h.fencedBy})
	serve := func(method, target, host string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, nil)
		if host != "" {
			r.Host = host
		}
		r.Header.Set("X-Forwarded-Host", "evil.example.com")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := serve("GET", "/", ""); w.Code != http.StatusOK {
		t.Fatalf("before the fence: %d", w.Code)
	}

	ca := h.fleet.CA()
	other, err := pki.LoadOrCreate(t.TempDir(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	tampered := announce(t, ca, 2, "hub-2", dashboard)
	tampered.Payload = announce(t, ca, 2, "hub-2", "https://evil.example.com").Payload
	for name, signed := range map[string]*pki.SignedHubAnnouncement{
		"another cluster's CA": announce(t, other, 2, "hub-2", dashboard),
		"changed payload":      tampered,
		"not a higher term":    announce(t, ca, 1, "hub-2", dashboard),
		"this hub itself":      announce(t, ca, 2, h.hubID(), dashboard),
		"unsigned":             {Payload: tampered.Payload},
	} {
		if err := h.AcceptSwitchAnnouncement(context.Background(), signed); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	if w := serve("GET", "/", ""); w.Code != http.StatusOK {
		t.Fatalf("after refused announcements: %d", w.Code)
	}

	if err := h.AcceptSwitchAnnouncement(context.Background(), announce(t, ca, 2, "hub-2", "10.0.0.2:8443", dashboard)); err != nil {
		t.Fatal(err)
	}
	if err := h.AcceptSwitchAnnouncement(context.Background(), announce(t, ca, 2, "hub-3", "https://evil.example.com")); !errors.Is(err, errFenceRefused) {
		t.Fatalf("a second hub at the same term: %v", err)
	}
	check := func() {
		t.Helper()
		for _, req := range [][3]string{
			{"GET", "/", ""},
			{"HEAD", "/nodes", ""},
			{"GET", "/?next=https://evil.example.com&redirect=//evil.example.com", "evil.example.com"},
			{"GET", "//evil.example.com/path", "evil.example.com"},
		} {
			w := serve(req[0], req[1], req[2])
			if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != dashboard {
				t.Fatalf("%v: %d to %q", req, w.Code, w.Header().Get("Location"))
			}
		}
		for _, path := range []string{"/api/servers", "/api/auth/login", "/api/app/v1/notify"} {
			w := serve("POST", path, "evil.example.com")
			var body struct{ Code, Address string }
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusServiceUnavailable || w.Header().Get("Location") != "" || body.Code != "fenced" || body.Address != dashboard {
				t.Fatalf("POST %s: %d %+v", path, w.Code, body)
			}
		}
		for _, path := range []string{"/api/database", "/healthz"} {
			if w := serve("GET", path, ""); w.Code != http.StatusOK {
				t.Fatalf("GET %s: %d", path, w.Code)
			}
		}
	}
	check()

	// A restart does not lift the fence.
	h.fence.Store(nil)
	h.fenceTerm = 0
	h.loadFence()
	check()
}

func TestFencedHubWithoutADashboardAddressRedirectsNowhere(t *testing.T) {
	t.Parallel()
	h := idleHub(t)
	// Not one of these is an https origin.
	bad := []string{"10.0.0.2:8443", "http://new.example.org", "https://user@new.example.org", "https://new.example.org/x", "https://new.example.org?a=b", "//new.example.org"}
	if err := h.AcceptSwitchAnnouncement(context.Background(), announce(t, h.fleet.CA(), 2, "hub-2", bad...)); err != nil {
		t.Fatal(err)
	}
	if got := h.fencedBy().Dashboard; got != "" {
		t.Fatalf("redirect target %q", got)
	}
}
