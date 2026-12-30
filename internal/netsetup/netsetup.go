package netsetup

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/CodexCircle/Regulus/internal/config"
)

// Network access modes.
const (
	ModeLoopback = "loopback"
	ModeHTTPS    = "https"
	ModeProxy    = "proxy"
)

// Request describes a desired network configuration.
type Request struct {
	Mode           string   `json:"mode"`
	Listen         string   `json:"listen"`
	PublicURL      string   `json:"public_url,omitempty"`
	TLSCert        string   `json:"tls_cert,omitempty"`
	TLSKey         string   `json:"tls_key,omitempty"`
	SelfSigned     bool     `json:"self_signed,omitempty"`
	TrustedProxies []string `json:"trusted_proxies,omitempty"`
}

// CheckItem is one validation or reachability check result.
type CheckItem struct {
	ID      string `json:"id"`
	Status  string `json:"status"` // pass, warn, fail
	Summary string `json:"summary"`
	Detail  string `json:"detail,omitempty"`
}

// ValidationResult is returned by Validate.
type ValidationResult struct {
	Valid   bool        `json:"valid"`
	Checks  []CheckItem `json:"checks"`
	Request Request     `json:"normalized"`
}

// State describes the current network configuration for the setup wizard.
type State struct {
	Mode           string   `json:"mode"`
	Listen         string   `json:"listen"`
	PublicURL      string   `json:"public_url"`
	TLSCert        string   `json:"tls_cert"`
	TLSKey         string   `json:"tls_key"`
	TrustedProxies []string `json:"trusted_proxies"`
	PasskeysReady  bool     `json:"passkeys_ready"`
	TerminalReady  bool     `json:"terminal_ready"`
	ConfigPath     string   `json:"config_path,omitempty"`
	ConfigWritable bool     `json:"config_writable"`
	EnvOverrides   []string `json:"env_overrides,omitempty"`
}

// Options allows tests to inject HTTP clients or data directories.
type Options struct {
	DataDir    string
	HTTPClient *http.Client
	SkipProbe  bool
}

// CurrentState inspects cfg and environment overrides to report the active mode.
func CurrentState(cfg config.Config, cfgPath string, getenv func(string) string) State {
	mode := ModeLoopback
	switch {
	case cfg.TLSCert != "" && cfg.TLSKey != "":
		mode = ModeHTTPS
	case len(cfg.TrustedProxies) > 0:
		mode = ModeProxy
	}
	var envOverrides []string
	if getenv != nil {
		for _, k := range []string{"REGULUS_LISTEN", "REGULUS_TLS_CERT", "REGULUS_TLS_KEY", "REGULUS_TRUSTED_PROXIES", "REGULUS_PUBLIC_URL"} {
			if getenv(k) != "" {
				envOverrides = append(envOverrides, k)
			}
		}
	}
	writable := false
	if cfgPath != "" {
		if f, err := os.OpenFile(cfgPath, os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			_ = f.Close()
			writable = true
		} else if os.IsNotExist(err) {
			if dir := filepath.Dir(cfgPath); dir != "" {
				if info, derr := os.Stat(dir); derr == nil && info.IsDir() {
					writable = true
				}
			}
		}
	}
	hasHTTPS := mode == ModeHTTPS || (mode == ModeProxy && strings.HasPrefix(strings.ToLower(cfg.PublicURL), "https://"))
	_, _, pubErr := config.ParsePublicURL(cfg.PublicURL)
	passkeysReady := cfg.PublicURL != "" && pubErr == nil && (strings.HasPrefix(strings.ToLower(cfg.PublicURL), "https://") || strings.Contains(cfg.PublicURL, "localhost") || strings.Contains(cfg.PublicURL, "127.0.0.1"))
	return State{
		Mode:           mode,
		Listen:         cfg.Listen,
		PublicURL:      cfg.PublicURL,
		TLSCert:        cfg.TLSCert,
		TLSKey:         cfg.TLSKey,
		TrustedProxies: cfg.TrustedProxies,
		PasskeysReady:  passkeysReady,
		TerminalReady:  hasHTTPS || strings.HasPrefix(cfg.Listen, "127.0.0.1:") || strings.HasPrefix(cfg.Listen, "[::1]:"),
		ConfigPath:     cfgPath,
		ConfigWritable: writable,
		EnvOverrides:   envOverrides,
	}
}

// Normalize fills sensible defaults for the chosen mode.
func Normalize(req Request, dataDir string) Request {
	req.Mode = strings.ToLower(strings.TrimSpace(req.Mode))
	req.Listen = strings.TrimSpace(req.Listen)
	req.PublicURL = strings.TrimRight(strings.TrimSpace(req.PublicURL), "/")
	req.TLSCert = strings.TrimSpace(req.TLSCert)
	req.TLSKey = strings.TrimSpace(req.TLSKey)

	switch req.Mode {
	case ModeLoopback:
		if req.Listen == "" {
			req.Listen = "127.0.0.1:8080"
		}
		req.TLSCert = ""
		req.TLSKey = ""
		req.TrustedProxies = nil
		req.SelfSigned = false
	case ModeHTTPS:
		if req.Listen == "" {
			req.Listen = "0.0.0.0:8443"
		}
		req.TrustedProxies = nil
		if req.SelfSigned && dataDir != "" {
			if req.TLSCert == "" {
				req.TLSCert = filepath.Join(dataDir, "tls", "hub.crt")
			}
			if req.TLSKey == "" {
				req.TLSKey = filepath.Join(dataDir, "tls", "hub.key")
			}
		}
	case ModeProxy:
		if req.Listen == "" {
			req.Listen = "127.0.0.1:8080"
		}
		req.TLSCert = ""
		req.TLSKey = ""
		req.SelfSigned = false
		if len(req.TrustedProxies) == 0 {
			req.TrustedProxies = []string{"127.0.0.1", "::1"}
		}
	}
	return req
}

// Validate checks configuration syntax, TLS certificates, public_url, and
// optionally probes reachability and forwarded headers.
func Validate(ctx context.Context, req Request, opts Options) ValidationResult {
	req = Normalize(req, opts.DataDir)
	var checks []CheckItem
	valid := true
	addFail := func(id, summary, detail string) {
		valid = false
		checks = append(checks, CheckItem{ID: id, Status: "fail", Summary: summary, Detail: detail})
	}
	addWarn := func(id, summary, detail string) {
		checks = append(checks, CheckItem{ID: id, Status: "warn", Summary: summary, Detail: detail})
	}
	addPass := func(id, summary, detail string) {
		checks = append(checks, CheckItem{ID: id, Status: "pass", Summary: summary, Detail: detail})
	}

	if req.Mode != ModeLoopback && req.Mode != ModeHTTPS && req.Mode != ModeProxy {
		addFail("mode", "unsupported network mode", fmt.Sprintf("got %q, want loopback, https, or proxy", req.Mode))
		return ValidationResult{Valid: false, Checks: checks, Request: req}
	}

	host, port, err := net.SplitHostPort(req.Listen)
	if err != nil || port == "" {
		addFail("listen", "invalid listen address", "must be host:port, e.g. 127.0.0.1:8080 or 0.0.0.0:8443")
	} else {
		if req.Mode == ModeLoopback {
			ip, ierr := netip.ParseAddr(host)
			if ierr != nil || !ip.IsLoopback() {
				addFail("listen", "loopback mode requires a loopback IP", fmt.Sprintf("%q is not 127.0.0.1 or ::1", host))
			} else {
				addPass("listen", "loopback listen address is valid", req.Listen)
			}
		} else {
			addPass("listen", "listen address is valid", req.Listen)
		}
	}

	if req.Mode == ModeHTTPS {
		if req.SelfSigned {
			addPass("tls", "a local self-signed ECDSA certificate will be generated on save", req.TLSCert)
		} else if req.TLSCert == "" || req.TLSKey == "" {
			addFail("tls", "tls_cert and tls_key are required for direct HTTPS", "provide PEM paths or enable self-signed generation")
		} else if _, err := tls.LoadX509KeyPair(req.TLSCert, req.TLSKey); err != nil {
			addFail("tls", "cannot load TLS certificate/key pair", "the certificate and key files could not be loaded as a valid PEM key pair")
		} else {
			addPass("tls", "TLS certificate and key pair loaded successfully", req.TLSCert)
		}
	}

	if req.Mode == ModeProxy {
		if _, err := config.ParseTrustedProxies(req.TrustedProxies); err != nil {
			addFail("trusted_proxies", "invalid trusted_proxies entry", err.Error())
		} else {
			addPass("trusted_proxies", "trusted proxy CIDRs are valid", strings.Join(req.TrustedProxies, ", "))
		}
	}

	if req.PublicURL != "" {
		if _, _, err := config.ParsePublicURL(req.PublicURL); err != nil {
			addFail("public_url", "invalid public_url", err.Error())
		} else {
			addPass("public_url", "public_url is valid (Passkeys enabled)", req.PublicURL)
		}
	} else if req.Mode == ModeHTTPS || req.Mode == ModeProxy {
		addWarn("public_url", "public_url is empty: Passkeys will remain disabled", "set https://<your-host> to enable Passkeys")
	}

	if !opts.SkipProbe && req.PublicURL != "" && valid {
		probe := probePublicURL(ctx, req.PublicURL, opts.HTTPClient)
		checks = append(checks, probe)
	}

	return ValidationResult{
		Valid:   valid,
		Checks:  checks,
		Request: req,
	}
}

func probePublicURL(ctx context.Context, publicURL string, client *http.Client) CheckItem {
	u, err := url.Parse(publicURL)
	if err != nil {
		return CheckItem{ID: "reachability", Status: "warn", Summary: "could not parse public_url for probe", Detail: err.Error()}
	}
	if client == nil {
		client = &http.Client{Timeout: 4 * time.Second}
	}
	c := *client
	if c.CheckRedirect == nil {
		c.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	target := strings.TrimRight(u.String(), "/") + "/healthz"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return CheckItem{ID: "reachability", Status: "warn", Summary: "could not build reachability probe"}
	}
	resp, err := c.Do(req)
	if err != nil {
		return CheckItem{
			ID:      "reachability",
			Status:  "warn",
			Summary: "public_url is not reachable from this host yet",
		}
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		return CheckItem{
			ID:      "reachability",
			Status:  "pass",
			Summary: "public_url responded to health probe",
			Detail:  fmt.Sprintf("HTTP %d from %s", resp.StatusCode, target),
		}
	}
	return CheckItem{
		ID:      "reachability",
		Status:  "warn",
		Summary: fmt.Sprintf("public_url returned HTTP %d", resp.StatusCode),
		Detail:  target,
	}
}

// EnsureSelfSigned generates an ECDSA P-256 self-signed certificate at
// certPath/keyPath when neither file exists. Existing files are never replaced:
// they are kept if they are a loadable pair, otherwise it returns an error.
func EnsureSelfSigned(certPath, keyPath, publicURL string) error {
	if certPath == "" || keyPath == "" {
		return errors.New("certPath and keyPath are required")
	}
	_, certErr := os.Stat(certPath)
	_, keyErr := os.Stat(keyPath)
	if !errors.Is(certErr, os.ErrNotExist) || !errors.Is(keyErr, os.ErrNotExist) {
		if _, err := tls.LoadX509KeyPair(certPath, keyPath); err != nil {
			return fmt.Errorf("existing certificate files are not replaced: %w", err)
		}
		return nil
	}
	if err := mkdirAs(filepath.Dir(keyPath), 0o700); err != nil {
		return err
	}
	if err := mkdirAs(filepath.Dir(certPath), 0o755); err != nil {
		return err
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	now := time.Now().Add(-time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "Regulus Hub"},
		NotBefore:    now,
		NotAfter:     now.Add(825 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		DNSNames:     []string{"localhost"},
	}
	if u, err := url.Parse(publicURL); err == nil && u.Hostname() != "" {
		h := u.Hostname()
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if err := writeAs(certPath, certPEM, 0o644); err != nil {
		return err
	}
	return writeAs(keyPath, keyPEM, 0o600)
}

// The setup command runs with sudo while the hub runs as its own user: what
// is written here must stay readable by the service.

// chownLike gives path the owner and group of ref.
func chownLike(path string, ref os.FileInfo) error {
	st, ok := ref.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	return os.Chown(path, int(st.Uid), int(st.Gid))
}

// mkdirAs creates dir, if missing, with the owner of its parent.
func mkdirAs(dir string, mode os.FileMode) error {
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	parent := filepath.Dir(dir)
	if err := mkdirAs(parent, 0o755); err != nil {
		return err
	}
	info, err := os.Stat(parent)
	if err != nil {
		return err
	}
	if err := os.Mkdir(dir, mode); err != nil {
		return err
	}
	return chownLike(dir, info)
}

// writeAs writes a new file with the owner of its directory.
func writeAs(path string, b []byte, mode os.FileMode) error {
	info, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, b, mode); err != nil {
		return err
	}
	if err := os.Chmod(path, mode); err != nil {
		return err
	}
	return chownLike(path, info)
}

// Apply validates req, generates a self-signed certificate if requested, and
// atomically updates cfgPath with the network settings.
func Apply(ctx context.Context, cfgPath string, req Request, opts Options) (ValidationResult, error) {
	req = Normalize(req, opts.DataDir)
	res := Validate(ctx, req, opts)
	if !res.Valid {
		return res, errors.New("network configuration validation failed")
	}
	if cfgPath == "" {
		return res, errors.New("config file path is required")
	}

	var doc yaml.Node
	if b, err := os.ReadFile(cfgPath); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		if err := yaml.Unmarshal(b, &doc); err != nil {
			return res, fmt.Errorf("parse %s: %w", cfgPath, err)
		}
	} else if err != nil && !os.IsNotExist(err) {
		return res, err
	}
	root, err := ensureMappingNode(&doc)
	if err != nil {
		return res, fmt.Errorf("parse %s: %w", cfgPath, err)
	}

	// Everything is checked: only now write the certificate.
	if req.Mode == ModeHTTPS && req.SelfSigned {
		if err := EnsureSelfSigned(req.TLSCert, req.TLSKey, req.PublicURL); err != nil {
			return res, fmt.Errorf("generate self-signed certificate: %w", err)
		}
		res.Request.SelfSigned = false
	}

	setYAMLString(root, "listen", req.Listen)
	setYAMLString(root, "public_url", req.PublicURL)
	setYAMLString(root, "tls_cert", req.TLSCert)
	setYAMLString(root, "tls_key", req.TLSKey)
	setYAMLStringSlice(root, "trusted_proxies", req.TrustedProxies)

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return res, err
	}
	if err := enc.Close(); err != nil {
		return res, err
	}
	out := buf.Bytes()
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		return res, err
	}
	tmp := cfgPath + ".tmp"
	// An existing file keeps its owner and mode (packaged: root:regulus 0640).
	ref, err := os.Stat(cfgPath)
	mode := os.FileMode(0o640)
	if err == nil {
		mode = ref.Mode().Perm()
	} else if ref, err = os.Stat(filepath.Dir(cfgPath)); err != nil {
		return res, err
	}
	if err := os.WriteFile(tmp, out, mode); err != nil {
		return res, err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return res, err
	}
	if err := chownLike(tmp, ref); err != nil {
		_ = os.Remove(tmp)
		return res, err
	}
	if err := os.Rename(tmp, cfgPath); err != nil {
		_ = os.Remove(tmp)
		return res, err
	}
	return res, nil
}

func ensureMappingNode(doc *yaml.Node) (*yaml.Node, error) {
	if doc.Kind == 0 {
		doc.Kind = yaml.DocumentNode
		m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		doc.Content = []*yaml.Node{m}
		return m, nil
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, errors.New("expected a YAML document")
	}
	root := doc.Content[0]
	if root.Kind == yaml.ScalarNode && root.Tag == "!!null" {
		root.Kind = yaml.MappingNode
		root.Tag = "!!map"
		root.Value = ""
		root.Content = nil
	}
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("expected a YAML mapping at the root")
	}
	return root, nil
}

func findYAMLKey(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func deleteYAMLKey(m *yaml.Node, idx int) {
	m.Content = append(m.Content[:idx], m.Content[idx+2:]...)
}

func setYAMLString(m *yaml.Node, key, val string) {
	idx := findYAMLKey(m, key)
	if val == "" {
		if idx >= 0 {
			deleteYAMLKey(m, idx)
		}
		return
	}
	if idx >= 0 {
		v := m.Content[idx+1]
		v.Kind = yaml.ScalarNode
		v.Tag = "!!str"
		v.Value = val
		v.Style = 0
		v.Content = nil
		return
	}
	m.Content = append(m.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: val},
	)
}

func setYAMLStringSlice(m *yaml.Node, key string, vals []string) {
	idx := findYAMLKey(m, key)
	if len(vals) == 0 {
		if idx >= 0 {
			deleteYAMLKey(m, idx)
		}
		return
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, v := range vals {
		seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
	}
	if idx >= 0 {
		seq.HeadComment = m.Content[idx+1].HeadComment
		seq.LineComment = m.Content[idx+1].LineComment
		seq.FootComment = m.Content[idx+1].FootComment
		m.Content[idx+1] = seq
		return
	}
	m.Content = append(m.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		seq,
	)
}
