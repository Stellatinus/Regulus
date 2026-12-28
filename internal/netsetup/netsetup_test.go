package netsetup

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
