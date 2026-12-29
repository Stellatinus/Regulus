package doctor

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/hostsync"
)

type fakeDockerRunner struct {
	dockerInstalled bool
	composeOK       bool
	daemonOK        bool
}

func (f fakeDockerRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	if name != "docker" {
		return nil, errors.New("not found")
	}
	if len(args) > 0 && args[0] == "--version" {
		if !f.dockerInstalled {
			return nil, errors.New("not installed")
		}
		return []byte("Docker version 27.0.1, build 1234"), nil
	}
	if len(args) >= 2 && args[0] == "compose" && args[1] == "version" {
		if !f.composeOK {
			return nil, errors.New("no compose")
		}
		return []byte("Docker Compose version v2.29.0"), nil
	}
	if len(args) > 0 && args[0] == "info" {
		if !f.daemonOK {
			return nil, errors.New("cannot connect to the Docker daemon")
		}
		return []byte("27.0.1"), nil
	}
	return nil, errors.New("unexpected command")
}

func writeTestCert(t *testing.T, path string, notBefore, notAfter time.Time) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	b := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorHealthyAndFailures(t *testing.T) {
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "data")
	pkiDir := filepath.Join(dataDir, "pki")
	if err := os.MkdirAll(pkiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "regulus.db"), []byte("sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	writeTestCert(t, filepath.Join(pkiDir, "ca.crt"), now.Add(-time.Hour), now.Add(365*24*time.Hour))

	// Create a real unix socket so root-helper check passes.
	sockPath := filepath.Join(tmp, "helper.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	cfg := config.Default()
	cfg.DataDir = dataDir
	cfg.Database.Type = "sqlite"

	unitDir := filepath.Join(tmp, "units")
	if err := os.MkdirAll(unitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hostOpts := hostsync.Options{
		UnitDirs:   []string{unitDir},
		HubDataDir: dataDir,
		Run: func(_ context.Context, name string, args ...string) error {
			return errors.New("disabled")
		},
	}

	rep := Run(context.Background(), Options{
		Config:       &cfg,
		HostOptions:  &hostOpts,
		SocketPath:   sockPath,
		DockerRunner: fakeDockerRunner{dockerInstalled: true, composeOK: true, daemonOK: true},
		RunCmd:       func(_ context.Context, _ string, _ ...string) error { return nil },
		StatFS:       func(string) (uint64, uint64, error) { return 20 << 30, 50 << 30, nil },
		Now:          func() time.Time { return now },
	})

	if rep.Status != StatusWarn {
		t.Fatalf("expected warn (no systemd units enabled), got %q: %+v", rep.Status, rep.Checks)
	}
	for _, c := range rep.Checks {
		if c.ID != "units" && c.Status != StatusPass {
			t.Errorf("check %s expected pass, got %s (%s)", c.ID, c.Status, c.Detail)
		}
	}

	// Test missing socket, stopped Docker, clock skew, low disk.
	repFail := Run(context.Background(), Options{
		Config:       &cfg,
		HostOptions:  &hostOpts,
		SocketPath:   filepath.Join(tmp, "missing.sock"),
		DockerRunner: fakeDockerRunner{dockerInstalled: true, composeOK: true, daemonOK: false},
		StatFS:       func(string) (uint64, uint64, error) { return 100 << 20, 50 << 30, nil },
		Now:          func() time.Time { return now.Add(-2 * time.Hour) },
	})
	if repFail.Status != StatusFail {
		t.Fatalf("expected fail, got %q", repFail.Status)
	}
	find := func(id string) CheckResult {
		for _, c := range repFail.Checks {
			if c.ID == id {
				return c
			}
		}
		t.Fatalf("missing check %s", id)
		return CheckResult{}
	}
	if c := find("root_helper_socket"); c.Status != StatusFail || !strings.Contains(c.Remediation, "regulus-helper.socket") {
		t.Errorf("unexpected root_helper_socket: %+v", c)
	}
	if c := find("docker"); c.Status != StatusFail || !strings.Contains(c.Remediation, "systemctl enable --now docker") {
		t.Errorf("unexpected docker: %+v", c)
	}
	if c := find("pki_clock"); c.Status != StatusFail || !strings.Contains(c.Summary, "clock skew") {
		t.Errorf("unexpected pki_clock: %+v", c)
	}
	if c := find("disk_space"); c.Status != StatusFail {
		t.Errorf("unexpected disk_space: %+v", c)
	}
}

func TestDoctorDockerOptionalWhenAppsDisabled(t *testing.T) {
	cfg := config.Default()
	c := checkDocker(context.Background(), &cfg, Options{
		DockerRunner: fakeDockerRunner{dockerInstalled: false},
	})
	if c.Status != StatusPass {
		t.Fatalf("expected pass when Docker is missing and Apps is not enabled, got %q (%s)", c.Status, c.Summary)
	}
	if !strings.Contains(c.Summary, "apps not enabled") {
		t.Errorf("unexpected summary: %q", c.Summary)
	}

	appsOn := true
	cWarn := checkDocker(context.Background(), &cfg, Options{
		AppsEnabled:  &appsOn,
		DockerRunner: fakeDockerRunner{dockerInstalled: false},
	})
	if cWarn.Status != StatusWarn {
		t.Fatalf("expected warn when Docker is missing and Apps is enabled, got %q (%s)", cWarn.Status, cWarn.Summary)
	}
	if cWarn.Remediation == "" {
		t.Errorf("expected remediation when Apps is enabled")
	}

	cfg.Features.Apps = &appsOn
	cCfg := checkDocker(context.Background(), &cfg, Options{
		DockerRunner: fakeDockerRunner{dockerInstalled: false},
	})
	if cCfg.Status != StatusWarn {
		t.Fatalf("expected warn when cfg.Features.Apps is true, got %q", cCfg.Status)
	}
}

