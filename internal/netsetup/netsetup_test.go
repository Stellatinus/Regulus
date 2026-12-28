package netsetup

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/CodexCircle/Regulus/internal/config"
)

func TestValidateModes(t *testing.T) {
	ctx := context.Background()

	// Loopback valid
	res := Validate(ctx, Request{Mode: ModeLoopback}, Options{SkipProbe: true})
	if !res.Valid {
		t.Fatalf("loopback should be valid: %+v", res.Checks)
	}
	if res.Request.Listen != "127.0.0.1:8080" {
		t.Fatalf("listen = %q, want 127.0.0.1:8080", res.Request.Listen)
	}

	// Loopback rejects non-loopback IP
	res = Validate(ctx, Request{Mode: ModeLoopback, Listen: "0.0.0.0:8080"}, Options{SkipProbe: true})
	if res.Valid {
		t.Fatalf("loopback should reject 0.0.0.0")
	}

	// Proxy mode with valid public_url and reachability probe
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	res = Validate(ctx, Request{
		Mode:           ModeProxy,
		PublicURL:      srv.URL,
		TrustedProxies: []string{"127.0.0.1"},
	}, Options{HTTPClient: srv.Client()})
	if !res.Valid {
		t.Fatalf("proxy should be valid: %+v", res.Checks)
	}
	foundReach := false
	for _, c := range res.Checks {
		if c.ID == "reachability" && c.Status == "pass" {
			foundReach = true
		}
	}
	if !foundReach {
		t.Fatalf("expected reachability pass, got %+v", res.Checks)
	}
}

func TestApplySelfSignedAndConfigRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("data_dir: "+tmp+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := Apply(context.Background(), cfgPath, Request{
		Mode:       ModeHTTPS,
		Listen:     "0.0.0.0:8443",
		PublicURL:  "https://hub.example.local:8443",
		SelfSigned: true,
	}, Options{DataDir: tmp, SkipProbe: true})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if !res.Valid {
		t.Fatalf("expected valid result: %+v", res.Checks)
	}

	cfg, err := config.Load([]string{"--config", cfgPath}, func(string) string { return "" }, nil)
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	if cfg.Listen != "0.0.0.0:8443" || cfg.PublicURL != "https://hub.example.local:8443" {
		t.Fatalf("unexpected loaded config: %+v", cfg)
	}
	if cfg.TLSCert == "" || cfg.TLSKey == "" {
		t.Fatalf("expected tls_cert and tls_key to be set")
	}
	state := CurrentState(cfg, cfgPath, func(string) string { return "" })
	if state.Mode != ModeHTTPS || !state.PasskeysReady || !state.TerminalReady || !state.ConfigWritable {
		t.Fatalf("unexpected state: %+v", state)
	}
}

// A refused request changes nothing (ENG-5): no certificate is written.
func TestApplyInvalidRequestWritesNoCertificate(t *testing.T) {
	dir := t.TempDir()
	req := Request{Mode: ModeHTTPS, Listen: "not-an-address", SelfSigned: true}
	if _, err := Apply(context.Background(), filepath.Join(dir, "config.yaml"), req, Options{DataDir: dir, SkipProbe: true}); err == nil {
		t.Fatal("want a validation error")
	}
	if _, err := os.Stat(filepath.Join(dir, "tls", "hub.crt")); !os.IsNotExist(err) {
		t.Fatalf("certificate written for a refused request: %v", err)
	}
}

// An existing certificate or key is never replaced (UPD-6).
func TestApplySelfSignedKeepsExistingFiles(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "my.crt"), filepath.Join(dir, "my.key")
	for _, p := range []string{cert, key} {
		if err := os.WriteFile(p, []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	req := Request{Mode: ModeHTTPS, SelfSigned: true, TLSCert: cert, TLSKey: key}
	_, err := Apply(context.Background(), filepath.Join(dir, "config.yaml"), req, Options{DataDir: dir, SkipProbe: true})
	if err == nil {
		t.Fatal("want a refusal: the files exist and are not a key pair")
	}
	for _, p := range []string{cert, key} {
		if b, _ := os.ReadFile(p); string(b) != "mine" {
			t.Fatalf("%s was overwritten", p)
		}
	}
}

// The command runs with sudo while the hub runs as its own user: config.yaml
// keeps its owner and mode, and new files take the owner of the directory they
// are in, or the hub cannot read them after the restart. The ownership part
// bites only when the test runs as root.
func TestApplyKeepsFilesReadableByTheService(t *testing.T) {
	dir := t.TempDir()
	uid, gid := os.Getuid(), os.Getgid()
	if uid == 0 {
		uid, gid = 65534, 65534
	}
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("listen: 127.0.0.1:8080\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, cfg} {
		if err := os.Chown(p, uid, gid); err != nil {
			t.Fatal(err)
		}
	}
	req := Request{Mode: ModeHTTPS, SelfSigned: true}
	if _, err := Apply(context.Background(), cfg, req, Options{DataDir: dir, SkipProbe: true}); err != nil {
		t.Fatal(err)
	}
	for p, mode := range map[string]os.FileMode{
		cfg:                                  0o640,
		filepath.Join(dir, "tls"):            0o700,
		filepath.Join(dir, "tls", "hub.crt"): 0o644,
		filepath.Join(dir, "tls", "hub.key"): 0o600,
	} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		st := info.Sys().(*syscall.Stat_t)
		if int(st.Uid) != uid || int(st.Gid) != gid {
			t.Errorf("%s owned by %d:%d, want %d:%d", p, st.Uid, st.Gid, uid, gid)
		}
		if got := info.Mode().Perm(); got != mode {
			t.Errorf("%s mode %o, want %o", p, got, mode)
		}
	}
}
