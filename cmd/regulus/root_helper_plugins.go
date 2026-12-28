package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"

	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/hostsync"
	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/store"
	"github.com/CodexCircle/Regulus/internal/update"
)

// pluginHelper says where the root helper finds what the plugin.* operations
// need (#466). The hub's settings come from the same two files the hub's
// service reads, so a custom data_dir, plugins_dir or plugin_sources needs no
// drop-in for regulus-helper.service.
type pluginHelper struct {
	configFile, envFile string
	// dataDir and pluginsDir are used when the files name none.
	dataDir, pluginsDir, stateDir string
	// ownerUID must own the files and the plugins directory: 0, except in tests.
	ownerUID int
}

// config builds the wiring of store.RegisterHelperOps.
func (p pluginHelper) config() store.HelperConfig {
	cfg := store.HelperConfig{
		Settings: p.settings,
		StateDir: p.stateDir,
		Verifier: store.SigstoreVerifier{Trust: update.PublicTrust(filepath.Join(p.stateDir, "tuf"))},
		Log:      slog.New(slog.NewTextHandler(os.Stderr, nil)),
		OwnerUID: p.ownerUID,
	}
	// Users and records only on the real helper: tests are not root.
	if p.ownerUID == 0 && os.Geteuid() == 0 {
		cfg.RecordsDir = plugin.DefaultRecordsDir
		cfg.GrantsDir = plugin.DefaultGrantsDir
		cfg.SysusersDir = "/etc/sysusers.d"
		cfg.PluginStateBaseDir = "/var/lib/regulus-plugins"
		cfg.UserManager = plugin.OSUserManager{}
	}
	if _, ok := update.ParseBuildVersion(version); ok {
		cfg.Version = version
	}
	return cfg
}

func (p pluginHelper) settings() (store.HelperSettings, error) {
	var args []string
	ok, err := p.trusted(p.configFile)
	if err != nil {
		return store.HelperSettings{}, err
	}
	if ok {
		args = []string{"-config", p.configFile}
	}
	env, err := p.trusted(p.envFile)
	if err != nil {
		return store.HelperSettings{}, err
	}
	c, err := config.Load(args, func(key string) string {
		// REGULUS_CONFIG would name a file that was not checked above.
		if !env || key == "REGULUS_CONFIG" {
			return ""
		}
		v, _ := hostsync.EnvValue(p.envFile, key)
		return v
	}, io.Discard)
	if err != nil {
		return store.HelperSettings{}, err
	}
	s := store.HelperSettings{DataDir: c.DataDir, PluginsDir: c.PluginsDir, Sources: c.PluginSources}
	if !filepath.IsAbs(s.DataDir) {
		s.DataDir = p.dataDir
	}
	if !filepath.IsAbs(s.PluginsDir) {
		s.PluginsDir = p.pluginsDir
	}
	return s, nil
}

// trusted says whether the file exists, and refuses one that somebody other
// than its owner can write or that the expected user does not own: it names
// the signer of a plugin source.
func (p pluginHelper) trusted(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 {
		return false, fmt.Errorf("%s is not a regular file that only its owner can write", path)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != p.ownerUID {
		return false, fmt.Errorf("%s is not owned by uid %d", path, p.ownerUID)
	}
	return true, nil
}
