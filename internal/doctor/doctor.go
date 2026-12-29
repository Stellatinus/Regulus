package doctor

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/hostsync"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/packaging"
)

// Check status values.
const (
	StatusPass = "pass"
	StatusWarn = "warn"
	StatusFail = "fail"
)

// CheckResult is the outcome of a single diagnostic check.
type CheckResult struct {
	ID          string `json:"id"`
	Category    string `json:"category"`
	Status      string `json:"status"`
	Summary     string `json:"summary"`
	Detail      string `json:"detail,omitempty"`
	Remediation string `json:"remediation,omitempty"`
}

// Report is the complete diagnostic report for this machine.
type Report struct {
	Role   string        `json:"role"`
	Status string        `json:"status"`
	Checks []CheckResult `json:"checks"`
}

// Options configures Run. Zero-value fields use system defaults and read-only
// probes; tests inject fakes to avoid touching the host.
type Options struct {
	ConfigPath   string
	Config       *config.Config
	AppsEnabled  *bool
	HostOptions  *hostsync.Options
	SocketPath   string
	DockerRunner apps.Runner
	RunCmd       func(ctx context.Context, name string, args ...string) error
	StatFS       func(path string) (freeBytes, totalBytes uint64, err error)
	DialTCP      func(ctx context.Context, addr string) error
	Now          func() time.Time
}

// Run executes all diagnostic checks and returns the aggregated Report.
func Run(ctx context.Context, opts Options) Report {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	cfg := opts.Config
	if cfg == nil {
		loaded := loadBestEffortConfig(opts.ConfigPath)
		cfg = &loaded
	}
	hostOpts := hostsync.Defaults(packaging.Units)
	if opts.HostOptions != nil {
		hostOpts = *opts.HostOptions
	}
	if cfg.DataDir != "" && hostOpts.HubDataDir == "" {
		hostOpts.HubDataDir = cfg.DataDir
	}
	if cfg.PluginsDir != "" && hostOpts.PluginsDir == "" {
		hostOpts.PluginsDir = cfg.PluginsDir
	}
	if opts.RunCmd != nil && hostOpts.Run == nil {
		hostOpts.Run = opts.RunCmd
	}

	isHub, isAgent := hostsync.Roles(ctx, hostOpts)
	role := "unknown"
	switch {
	case isHub && isAgent:
		role = "hub+agent"
	case isHub:
		role = "hub"
	case isAgent:
		role = "agent"
	}

	var checks []CheckResult
	checks = append(checks, checkUnits(ctx, hostOpts, isHub, isAgent))
	checks = append(checks, checkRootHelper(ctx, opts))
	checks = append(checks, checkPermissions(cfg)...)
	checks = append(checks, checkDocker(ctx, cfg, opts))
	checks = append(checks, checkDatabase(ctx, cfg, opts))
	checks = append(checks, checkPKIAndClock(cfg, now()))
	checks = append(checks, checkDiskSpace(cfg, opts)...)

	return Report{
		Role:   role,
		Status: worstStatus(checks),
		Checks: checks,
	}
}

func loadBestEffortConfig(path string) config.Config {
	var args []string
	if path != "" {
		args = []string{"--config", path}
	}
	cfg, err := config.Load(args, os.Getenv, nil)
	if err != nil {
		return config.Default()
	}
	return cfg
}

func worstStatus(checks []CheckResult) string {
	status := StatusPass
	for _, c := range checks {
		if c.Status == StatusFail {
			return StatusFail
		}
		if c.Status == StatusWarn {
			status = StatusWarn
		}
	}
	return status
}

func checkUnits(ctx context.Context, o hostsync.Options, isHub, isAgent bool) CheckResult {
	if !isHub && !isAgent {
		return CheckResult{
			ID:       "units",
			Category: "units",
			Status:   StatusWarn,
			Summary:  "no systemd hub or agent update unit enabled",
			Detail:   "neither regulus-update.path nor regulus-agent-update.path is enabled on this machine",
		}
	}
	items := hostsync.Check(ctx, o)
	var missingFixable, missingManual, inactive, differs []string
	for _, it := range items {
		if !it.Problem() {
			continue
		}
		switch it.Status {
		case hostsync.StatusMissing, hostsync.StatusWrong:
			if it.Fixable {
				missingFixable = append(missingFixable, it.Name)
			} else {
				missingManual = append(missingManual, it.Name)
			}
		case hostsync.StatusInactive:
			inactive = append(inactive, it.Name)
		case hostsync.StatusDiffers:
			differs = append(differs, it.Name)
		}
	}
	if len(missingFixable) == 0 && len(missingManual) == 0 && len(inactive) == 0 && len(differs) == 0 {
		return CheckResult{
			ID:       "units",
			Category: "units",
			Status:   StatusPass,
			Summary:  "all expected systemd units and host items are present",
		}
	}
	var parts []string
	var cmds []string
	if len(missingFixable) > 0 {
		parts = append(parts, "missing: "+strings.Join(missingFixable, ", "))
		cmds = append(cmds, "sudo regulus host-sync")
	}
	if len(missingManual) > 0 {
		parts = append(parts, "requires installer: "+strings.Join(missingManual, ", "))
	}
	if len(inactive) > 0 {
		parts = append(parts, "inactive: "+strings.Join(inactive, ", "))
		cmds = append(cmds, "sudo systemctl enable --now "+strings.Join(inactive, " "))
	}
	if len(differs) > 0 {
		parts = append(parts, "differs from package: "+strings.Join(differs, ", "))
	}
	status := StatusWarn
	if len(missingFixable) > 0 || len(missingManual) > 0 {
		status = StatusFail
	}
	return CheckResult{
		ID:          "units",
		Category:    "units",
		Status:      status,
		Summary:     "systemd units or host items need attention",
		Detail:      strings.Join(parts, "; "),
		Remediation: strings.Join(cmds, " && "),
	}
}

func checkRootHelper(ctx context.Context, opts Options) CheckResult {
	sock := opts.SocketPath
	if sock == "" {
		sock = roothelper.DefaultSocketPath
	}
	info, err := os.Stat(sock)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return CheckResult{
				ID:          "root_helper_socket",
				Category:    "root_helper",
				Status:      StatusFail,
				Summary:     "root-helper socket is missing",
				Detail:      sock + " does not exist",
				Remediation: "sudo systemctl enable --now regulus-helper.socket",
			}
		}
		return CheckResult{
			ID:          "root_helper_socket",
			Category:    "root_helper",
			Status:      StatusFail,
			Summary:     "cannot inspect root-helper socket",
			Detail:      err.Error(),
			Remediation: "sudo regulus host-sync && sudo systemctl enable --now regulus-helper.socket",
		}
	}
	if info.Mode()&os.ModeSocket == 0 {
		return CheckResult{
			ID:          "root_helper_socket",
			Category:    "root_helper",
			Status:      StatusFail,
			Summary:     "root-helper path is not a Unix socket",
			Detail:      sock + " has mode " + info.Mode().String(),
			Remediation: "sudo rm -f " + sock + " && sudo systemctl restart regulus-helper.socket",
		}
	}
	if opts.RunCmd != nil {
		if err := opts.RunCmd(ctx, "systemctl", "is-active", "--quiet", "regulus-helper.socket"); err != nil {
			return CheckResult{
				ID:          "root_helper_socket",
				Category:    "root_helper",
				Status:      StatusWarn,
				Summary:     "root-helper socket exists but regulus-helper.socket is not active",
				Detail:      sock,
				Remediation: "sudo systemctl enable --now regulus-helper.socket",
			}
		}
	}
	return CheckResult{
		ID:       "root_helper_socket",
		Category: "root_helper",
		Status:   StatusPass,
		Summary:  "root-helper socket is present",
		Detail:   sock,
	}
}

func checkPermissions(cfg *config.Config) []CheckResult {
	var out []CheckResult
	if cfg.DataDir != "" {
		out = append(out, checkDirWritable("data_dir", cfg.DataDir, "sudo regulus host-sync"))
	}
	if cfg.PluginsDir != "" {
		info, err := os.Stat(cfg.PluginsDir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			out = append(out, CheckResult{
				ID:          "plugins_dir",
				Category:    "permissions",
				Status:      StatusWarn,
				Summary:     "plugins directory does not exist",
				Detail:      cfg.PluginsDir,
				Remediation: "sudo regulus host-sync",
			})
		case err != nil || !info.IsDir():
			out = append(out, CheckResult{
				ID:          "plugins_dir",
				Category:    "permissions",
				Status:      StatusFail,
				Summary:     "plugins directory is not accessible",
				Detail:      cfg.PluginsDir,
				Remediation: "sudo regulus host-sync",
			})
		default:
			out = append(out, CheckResult{
				ID:       "plugins_dir",
				Category: "permissions",
				Status:   StatusPass,
				Summary:  "plugins directory is accessible",
				Detail:   cfg.PluginsDir,
			})
		}
	}
	return out
}

func checkDirWritable(id, dir, remediation string) CheckResult {
	info, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return CheckResult{
				ID:          id,
				Category:    "permissions",
				Status:      StatusFail,
				Summary:     id + " does not exist",
				Detail:      dir,
				Remediation: remediation,
			}
		}
		return CheckResult{
			ID:          id,
			Category:    "permissions",
			Status:      StatusFail,
			Summary:     id + " cannot be inspected",
			Detail:      fmt.Sprintf("%s: %v", dir, err),
			Remediation: remediation,
		}
	}
	if !info.IsDir() {
		return CheckResult{
			ID:          id,
			Category:    "permissions",
			Status:      StatusFail,
			Summary:     id + " is not a directory",
			Detail:      dir,
			Remediation: remediation,
		}
	}
	return CheckResult{
		ID:       id,
		Category: "permissions",
		Status:   StatusPass,
		Summary:  id + " directory is present",
		Detail:   fmt.Sprintf("%s (mode %04o)", dir, info.Mode().Perm()),
	}
}

func isAppsEnabled(cfg *config.Config, opts Options) bool {
	if opts.AppsEnabled != nil {
		return *opts.AppsEnabled
	}
	if cfg != nil && cfg.Features.Apps != nil {
		return *cfg.Features.Apps
	}
	return false
}

func checkDocker(ctx context.Context, cfg *config.Config, opts Options) CheckResult {
	runner := opts.DockerRunner
	if runner == nil {
		runner = apps.ExecRunner{}
	}
	rt := apps.ProbeClient(ctx, runner, apps.ReadOSRelease("/etc/os-release"))
	if ver, ok := apps.CheckDaemon(ctx, runner); ok {
		rt.Running = true
		if rt.Version == "" {
			rt.Version = ver
		}
	}
	rt.Checked = true
	rt.Finish()
	if !rt.Installed {
		if !isAppsEnabled(cfg, opts) {
			return CheckResult{
				ID:       "docker",
				Category: "docker",
				Status:   StatusPass,
				Summary:  "Docker is not installed (apps not enabled)",
				Detail:   "optional; required only when Apps is enabled",
			}
		}
		return CheckResult{
			ID:          "docker",
			Category:    "docker",
			Status:      StatusWarn,
			Summary:     "Docker is not installed (apps enabled)",
			Remediation: "sudo apt-get update && sudo apt-get install -y docker.io docker-compose-v2",
		}
	}
	if !rt.Compose {
		return CheckResult{
			ID:          "docker",
			Category:    "docker",
			Status:      StatusFail,
			Summary:     "Docker is installed but Compose plugin is missing",
			Detail:      "version: " + rt.Version,
			Remediation: "sudo apt-get update && sudo apt-get install -y docker-compose-v2",
		}
	}
	if !rt.Running {
		return CheckResult{
			ID:          "docker",
			Category:    "docker",
			Status:      StatusFail,
			Summary:     "Docker is installed but daemon is not reachable",
			Detail:      "version: " + rt.Version,
			Remediation: "sudo systemctl enable --now docker",
		}
	}
	return CheckResult{
		ID:       "docker",
		Category: "docker",
		Status:   StatusPass,
		Summary:  "Docker and Compose are ready",
		Detail:   fmt.Sprintf("docker %s, compose %s", rt.Version, rt.ComposeVersion),
	}
}

func checkDatabase(ctx context.Context, cfg *config.Config, opts Options) CheckResult {
	dbType := strings.ToLower(strings.TrimSpace(cfg.Database.Type))
	if dbType == "" || dbType == "sqlite" {
		if cfg.DataDir == "" {
			return CheckResult{
				ID:       "database",
				Category: "database",
				Status:   StatusWarn,
				Summary:  "SQLite database path unknown (data_dir is empty)",
			}
		}
		dbPath := filepath.Join(cfg.DataDir, "regulus.db")
		info, err := os.Stat(dbPath)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return CheckResult{
					ID:       "database",
					Category: "database",
					Status:   StatusWarn,
					Summary:  "SQLite database has not been initialized yet",
					Detail:   dbPath,
				}
			}
			return CheckResult{
				ID:          "database",
				Category:    "database",
				Status:      StatusFail,
				Summary:     "SQLite database cannot be inspected",
				Detail:      err.Error(),
				Remediation: "sudo regulus db check",
			}
		}
		return CheckResult{
			ID:       "database",
			Category: "database",
			Status:   StatusPass,
			Summary:  "SQLite database file is present",
			Detail:   fmt.Sprintf("%s (%d bytes)", dbPath, info.Size()),
		}
	}

	if dbType == "postgres" {
		addr := net.JoinHostPort(cfg.Database.Host, fmt.Sprintf("%d", cfg.Database.Port))
		dial := opts.DialTCP
		if dial == nil {
			dial = func(ctx context.Context, target string) error {
				d := net.Dialer{Timeout: 3 * time.Second}
				conn, err := d.DialContext(ctx, "tcp", target)
				if err != nil {
					return err
				}
				return conn.Close()
			}
		}
		if err := dial(ctx, addr); err != nil {
			return CheckResult{
				ID:          "database",
				Category:    "database",
				Status:      StatusFail,
				Summary:     "PostgreSQL server is not reachable",
				Detail:      fmt.Sprintf("%s: %v", addr, err),
				Remediation: "sudo regulus db check",
			}
		}
		return CheckResult{
			ID:       "database",
			Category: "database",
			Status:   StatusPass,
			Summary:  "PostgreSQL server is reachable",
			Detail:   addr,
		}
	}

	return CheckResult{
		ID:       "database",
		Category: "database",
		Status:   StatusWarn,
		Summary:  "unknown database.type " + dbType,
	}
}

func checkPKIAndClock(cfg *config.Config, now time.Time) CheckResult {
	if now.Year() < 2024 {
		return CheckResult{
			ID:          "pki_clock",
			Category:    "pki",
			Status:      StatusFail,
			Summary:     "system clock appears to be in the past",
			Detail:      now.UTC().Format(time.RFC3339),
			Remediation: "sudo timedatectl set-ntp true",
		}
	}
	if cfg.DataDir == "" {
		return CheckResult{
			ID:       "pki_clock",
			Category: "pki",
			Status:   StatusPass,
			Summary:  "system clock is plausible (no data_dir configured for PKI)",
		}
	}
	pkiDir := filepath.Join(cfg.DataDir, "pki")
	entries, err := os.ReadDir(pkiDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return CheckResult{
				ID:       "pki_clock",
				Category: "pki",
				Status:   StatusWarn,
				Summary:  "PKI directory not initialized yet",
				Detail:   pkiDir,
			}
		}
		return CheckResult{
			ID:       "pki_clock",
			Category: "pki",
			Status:   StatusFail,
			Summary:  "cannot read PKI directory",
			Detail:   err.Error(),
		}
	}
	var checked int
	var expiringSoon []string
	for _, e := range entries {
		if e.IsDir() || (!strings.HasSuffix(e.Name(), ".crt") && !strings.HasSuffix(e.Name(), ".pem")) {
			continue
		}
		if strings.Contains(e.Name(), "key") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(pkiDir, e.Name()))
		if err != nil {
			continue
		}
		for len(b) > 0 {
			var block *pem.Block
			block, b = pem.Decode(b)
			if block == nil {
				break
			}
			if block.Type != "CERTIFICATE" {
				continue
			}
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return CheckResult{
					ID:       "pki_clock",
					Category: "pki",
					Status:   StatusFail,
					Summary:  "corrupt PKI certificate in " + e.Name(),
					Detail:   err.Error(),
				}
			}
			checked++
			if now.Before(cert.NotBefore) {
				return CheckResult{
					ID:          "pki_clock",
					Category:    "pki",
					Status:      StatusFail,
					Summary:     "clock skew detected: certificate is not valid yet",
					Detail:      fmt.Sprintf("%s NotBefore=%s now=%s", e.Name(), cert.NotBefore.UTC().Format(time.RFC3339), now.UTC().Format(time.RFC3339)),
					Remediation: "sudo timedatectl set-ntp true",
				}
			}
			if now.After(cert.NotAfter) {
				return CheckResult{
					ID:       "pki_clock",
					Category: "pki",
					Status:   StatusFail,
					Summary:  "PKI certificate expired: " + e.Name(),
					Detail:   fmt.Sprintf("NotAfter=%s", cert.NotAfter.UTC().Format(time.RFC3339)),
				}
			}
			if cert.NotAfter.Sub(now) < 30*24*time.Hour {
				expiringSoon = append(expiringSoon, e.Name())
			}
		}
	}
	if len(expiringSoon) > 0 {
		return CheckResult{
			ID:       "pki_clock",
			Category: "pki",
			Status:   StatusWarn,
			Summary:  "PKI certificate expiring within 30 days",
			Detail:   strings.Join(expiringSoon, ", "),
		}
	}
	return CheckResult{
		ID:       "pki_clock",
		Category: "pki",
		Status:   StatusPass,
		Summary:  fmt.Sprintf("system clock and PKI certificates valid (%d checked)", checked),
	}
}

func checkDiskSpace(cfg *config.Config, opts Options) []CheckResult {
	statFS := opts.StatFS
	if statFS == nil {
		statFS = defaultStatFS
	}
	path := cfg.DataDir
	if path == "" {
		path = "/"
	}
	if _, err := os.Stat(path); err != nil {
		path = "/"
	}
	free, total, err := statFS(path)
	if err != nil {
		return []CheckResult{{
			ID:       "disk_space",
			Category: "disk",
			Status:   StatusWarn,
			Summary:  "could not inspect disk space",
			Detail:   err.Error(),
		}}
	}
	if total == 0 {
		return nil
	}
	pctFree := float64(free) * 100 / float64(total)
	detail := fmt.Sprintf("%s: %s free of %s (%.1f%%)", path, formatBytes(free), formatBytes(total), pctFree)
	const (
		minFailBytes = 256 << 20
		minWarnBytes = 1 << 30
	)
	if free < minFailBytes || pctFree < 5 {
		return []CheckResult{{
			ID:          "disk_space",
			Category:    "disk",
			Status:      StatusFail,
			Summary:     "critically low disk space",
			Detail:      detail,
			Remediation: "docker image prune -f && sudo journalctl --vacuum-size=200M",
		}}
	}
	if free < minWarnBytes || pctFree < 15 {
		return []CheckResult{{
			ID:          "disk_space",
			Category:    "disk",
			Status:      StatusWarn,
			Summary:     "low disk space",
			Detail:      detail,
			Remediation: "docker image prune -f",
		}}
	}
	return []CheckResult{{
		ID:       "disk_space",
		Category: "disk",
		Status:   StatusPass,
		Summary:  "sufficient disk space available",
		Detail:   detail,
	}}
}

func defaultStatFS(path string) (uint64, uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	bsize := uint64(st.Bsize)
	return st.Bavail * bsize, st.Blocks * bsize, nil
}

func formatBytes(b uint64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(b)/(1<<20))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
