// Package config loads the hub configuration. Sources are applied in this
// order, each one overriding the previous: built-in defaults, configuration
// file (YAML), environment variables, command-line flags. It also reads and
// changes single settings for the console and `regulus config`; their errors
// are *SettingError values with a code a GUI can translate (it has no texts
// in any language but English itself).
package config

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/store"
)

// Config is the complete hub configuration.
type Config struct {
	// Listen is the address the HTTP server (dashboard and API) listens on.
	// The default is the loopback address only (#197): the port serves plain
	// HTTP unless TLSCert and TLSKey are set, so reaching it from other
	// machines is a choice the administrator makes, with a reverse proxy, with
	// TLS here, or knowingly without.
	Listen string `yaml:"listen"`
	// TLSCert and TLSKey are the PEM files of the certificate (with its chain)
	// and the private key the HTTP server uses. Both set: the dashboard and the
	// API are served over HTTPS only, and the files are read again when they
	// change. Both empty: plain HTTP. The key must be readable by the user the
	// hub runs as. A pair of paths, so they are edited in the file (or with
	// REGULUS_TLS_CERT and REGULUS_TLS_KEY), not one at a time with
	// `regulus config set`, like trusted_proxies.
	TLSCert string `yaml:"tls_cert"`
	TLSKey  string `yaml:"tls_key"`
	// PublicURL is the address people use to reach the dashboard, such as
	// https://hub.example.com. It is the relying party of passkeys (#50): the
	// RP ID is its host and the allowed origin is the address itself. Empty
	// turns passkeys off. It must be HTTPS, or HTTP on localhost. Changing it
	// invalidates the passkeys already registered.
	PublicURL string `yaml:"public_url"`
	// AgentListen is the address where remote agents connect (gRPC over TLS
	// with client certificates). Empty keeps remote agents off: only the
	// built-in agent can then connect.
	AgentListen string `yaml:"agent_listen"`
	// TrustedProxies lists the reverse proxies (CIDR blocks or single
	// addresses) whose X-Forwarded-For and X-Forwarded-Proto headers the hub
	// believes. Empty: the headers are ignored and the client address is the
	// peer of the connection. Set it to the proxy's address, for example
	// ["127.0.0.1"], when the hub listens behind one; otherwise every client
	// shares the proxy's address in the login limit, the audit log and the
	// session list. A list, so it is edited in the file or with
	// REGULUS_TRUSTED_PROXIES (comma separated), not with `regulus config set`.
	TrustedProxies []string `yaml:"trusted_proxies"`
	// DataDir is the directory where the hub stores its database.
	DataDir string `yaml:"data_dir"`
	// BuiltinAgent runs an agent inside the hub, so the hub's own server is
	// managed like any other.
	BuiltinAgent bool `yaml:"builtin_agent"`
	// MetricsInterval is how often agents report their metrics to the hub.
	MetricsInterval time.Duration `yaml:"metrics_interval"`
	// MetricsBudget bounds the memory of the hub's metrics history, for all
	// agents together (#333). A size such as 256MiB. When the estimate goes
	// over it, the oldest samples of any agent are dropped first.
	MetricsBudget ByteSize `yaml:"metrics_budget"`
	// MetricsRetention1m and MetricsRetention15m are how long the hub keeps the
	// 1-minute and the 15-minute tier of the stored metrics history (#405,
	// docs/architecture.md). Days such as 3d; 0 turns a tier off.
	MetricsRetention1m  Retention `yaml:"metrics_retention_1m"`
	MetricsRetention15m Retention `yaml:"metrics_retention_15m"`
	// DiskHealthInterval is how often the hub keeps a sample of the
	// S.M.A.R.T. health of each disk (#149, docs/disk-health.md); agents read
	// every 15 minutes, so a shorter value keeps every reading.
	DiskHealthInterval time.Duration `yaml:"disk_health_interval"`
	// DiskHealthRetention is how long the history of a disk's health is kept.
	// Samples older than 90 days are thinned to one a day.
	DiskHealthRetention Retention `yaml:"disk_health_retention"`
	// PluginsDir, when set, is the directory of the plugins the hub runs, each
	// as its own process with the role hub (docs/plugins/runtime.md). Empty:
	// no plugin is run.
	PluginsDir string `yaml:"plugins_dir"`
	// PluginSources are the plugin sources besides the official one, which is
	// built in (docs/plugins/store.md, "Other sources and trust"). Each must
	// pin the identity that signs its index.
	PluginSources []store.Source `yaml:"plugin_sources"`
	Database      Database       `yaml:"database"`
	Log           Log            `yaml:"log"`
	Console       Console        `yaml:"console"`
	Updates       Updates        `yaml:"updates"`
	Prometheus    Prometheus     `yaml:"prometheus"`
	Features      FeaturesConfig `yaml:"features"`
	Plugins       PluginsConfig  `yaml:"plugins"`
	Failover      FailoverConfig `yaml:"failover"`
	// Workloads is the node-local opt-in to hosting container workloads (SEC-2);
	// off by default (SEC-1). A pure hub never hosts workloads (NODE-1).
	Workloads bool `yaml:"workloads"`
	// Protection is the node-local opt-in to detecting the protection
	// managers (#762); off by default (SEC-1).
	Protection bool `yaml:"protection"`
	// PrivilegedActions is the node-local opt-in to privileged root-helper
	// operations (host repair, apt, power, #1007); off by default (SEC-1, SEC-2).
	PrivilegedActions bool `yaml:"privileged_actions"`
	// Smart is the node-local opt-in to reading S.M.A.R.T. disk health
	// through the unified root helper (#1012); off by default (SEC-1, SEC-2).
	Smart bool `yaml:"smart"`
}

// FailoverConfig configures failure detection and Policy B activation on a
// redundant hub (#1088, decision 0108).
type FailoverConfig struct {
	OutageTime   time.Duration `yaml:"outage_time"`
	ReportWindow time.Duration `yaml:"report_window"`
	HoldDown     time.Duration `yaml:"hold_down"`
	Automatic    *bool         `yaml:"automatic"`
	FlapLimit    int           `yaml:"flap_limit"`
	FlapWindow   time.Duration `yaml:"flap_window"`
}

// DefaultFailover returns the conservative defaults of decision 0108.
func DefaultFailover() FailoverConfig {
	auto := true
	return FailoverConfig{
		OutageTime:   60 * time.Second,
		ReportWindow: 30 * time.Second,
		HoldDown:     5 * time.Minute,
		Automatic:    &auto,
		FlapLimit:    3,
		FlapWindow:   time.Hour,
	}
}

// PluginsConfig configures plugin runtime isolation (#1125, #267).
type PluginsConfig struct {
	// Isolation controls how hub plugins are run: "" / "systemd" (default,
	// each plugin in regulus-plugin@<id>.service under its own user via the
	// root helper) or "none" (legacy in-process/direct exec, insecure).
	Isolation string `yaml:"isolation"`
}

// FeaturesConfig holds optional configuration-file overrides for the hub's
// feature switches (#474, #1138). A nil pointer means the hub database decides.
type FeaturesConfig struct {
	Plugins     *bool `yaml:"plugins"`
	Apps        *bool `yaml:"apps"`
	Automations *bool `yaml:"automations"`
}

// MinMetricsTokenLength is the shortest accepted prometheus.token: the token is
// the only thing between the metrics endpoint and whoever can reach the port.
const MinMetricsTokenLength = 32

// Prometheus configures GET /metrics, the hub's own figures and the latest
// figures of each server in the Prometheus text format (#389). It is off by
// default. The endpoint is not behind a login, so it needs a bearer token; the
// token is read only from the environment (REGULUS_PROMETHEUS_TOKEN), like the
// database password, and never shown or written to the configuration file.
type Prometheus struct {
	Enabled bool `yaml:"enabled"`
	// Token is the bearer secret a scraper sends in the Authorization header.
	Token string `yaml:"-"`
}

// Database says where the hub keeps its data: a SQLite file in data_dir (the
// default) or a PostgreSQL server the administrator prepared. The password is
// not part of the YAML file on purpose: it is read only from the environment
// (REGULUS_DATABASE_PASSWORD, in /etc/regulus/regulus.env, readable by root and
// the regulus group only), so `regulus config`, the console, the dashboard and
// the configuration file never hold it.
type Database struct {
	// Type is sqlite or postgres.
	Type string `yaml:"type"`
	// Host, Port, Name and User say how to reach PostgreSQL.
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
	Name string `yaml:"name"`
	User string `yaml:"user"`
	// SSLMode is the libpq sslmode: disable, allow, prefer, require, verify-ca
	// or verify-full.
	SSLMode string `yaml:"sslmode"`
	// SSLRootCert is the path of the CA certificate that signed the server's.
	SSLRootCert string `yaml:"sslrootcert"`
	// Schema is the PostgreSQL schema that holds the tables; empty is public.
	Schema string `yaml:"schema"`
	// Password comes from the environment only.
	Password string `yaml:"-"`
}

// Storage returns the settings in the form the storage package opens.
func (c Config) Storage() storage.Config {
	ssl := c.Database.SSLMode
	if ssl == "" {
		ssl = storage.DefaultSSLMode(c.Database.Host)
	}
	return storage.Config{
		Type: c.Database.Type, DataDir: c.DataDir,
		Host: c.Database.Host, Port: c.Database.Port, Name: c.Database.Name, User: c.Database.User,
		Password: c.Database.Password, SSLMode: ssl, SSLRootCert: c.Database.SSLRootCert,
		Schema: c.Database.Schema,
	}
}

// Bounds of updates.check_every (#686): below an hour the anonymous limit of
// the GitHub API starts to matter, and a week is the longest useful silence.
const (
	MinUpdatesCheckEvery = time.Hour
	MaxUpdatesCheckEvery = 7 * 24 * time.Hour
)

// validUpdatesCheckEvery says whether d is a whole number of minutes inside the
// bounds (ENG-6).
func validUpdatesCheckEvery(d time.Duration) bool {
	return d >= MinUpdatesCheckEvery && d <= MaxUpdatesCheckEvery && d%time.Minute == 0
}

// Updates configures how the hub looks for new releases. What happens when one
// is found (the mode and the channel) is chosen in the dashboard.
type Updates struct {
	// Check lets the hub ask GitHub for new releases every few hours. Turn it
	// off on a hub that must not contact the internet.
	Check bool `yaml:"check"`
	// CheckEvery fixes how often the hub asks, in whole minutes (#686). Zero,
	// the default, leaves the choice to the dashboard (six hours until then);
	// a value here wins over the dashboard (ARCH-9).
	CheckEvery time.Duration `yaml:"check_every"`
	// Apply lets the hub ask for a downloaded release to be installed, by the
	// root-owned helper that systemd starts (regulus-update.path). The
	// installer turns it on together with that unit; without the unit nothing
	// would pick the request up.
	Apply bool `yaml:"apply"`
	// GitHubToken is an optional GitHub token for the release list (#447). It
	// only raises the rate limit of the GitHub API (60 requests an hour per
	// address without it) and plays no part in trust, which comes from the
	// Sigstore signature of checksums.txt. Like the database password it is
	// read only from the environment (REGULUS_UPDATES_GITHUB_TOKEN) and never
	// shown or written to the configuration file.
	GitHubToken string `yaml:"-"`
}

// Console configures the interactive terminal console (`regulus`).
type Console struct {
	// TUI turns the full-screen console on. When false, `regulus` prints the
	// same information as plain text.
	TUI bool `yaml:"tui"`
}

// MinMetricsInterval is the shortest accepted metrics interval.
const MinMetricsInterval = time.Second

// Log configures logging.
type Log struct {
	// Level is one of debug, info, warn, error.
	Level string `yaml:"level"`
	// Format is one of text, json.
	Format string `yaml:"format"`
}

// DefaultListen is the address of the dashboard when nothing else is set: the
// loopback interface only (#197). Earlier versions used ":8080", every
// interface; an upgraded package keeps that (docs/installation.md).
const DefaultListen = "127.0.0.1:8080"

// Default returns the built-in defaults.
func Default() Config {
	return Config{
		Listen:              DefaultListen,
		DataDir:             "data",
		BuiltinAgent:        true,
		MetricsInterval:     10 * time.Second,
		MetricsBudget:       defaultMetricsBudget(),
		MetricsRetention1m:  DefaultRetention1m,
		MetricsRetention15m: DefaultRetention15m,
		DiskHealthInterval:  DefaultDiskHealthInterval,
		DiskHealthRetention: DefaultDiskHealthRetention,
		Database:            Database{Type: storage.TypeSQLite, Port: 5432, Name: "regulus", User: "regulus", SSLMode: "prefer"},
		Log:                 Log{Level: "info", Format: "text"},
		Console:             Console{TUI: true},
		Updates:             Updates{Check: true},
		Failover:            DefaultFailover(),
	}
}

// TLS reports whether the HTTP server is configured to serve HTTPS. Whether
// both files are set and usable is checked when the hub starts.
func (c Config) TLS() bool { return c.TLSCert != "" || c.TLSKey != "" }

// Scheme is "https" when the HTTP server serves TLS, else "http".
func (c Config) Scheme() string {
	if c.TLS() {
		return "https"
	}
	return "http"
}

// DashboardURL is where to open the dashboard on the machine that runs the
// hub: an address that listens everywhere is reached as localhost.
func (c Config) DashboardURL() string {
	host, port, err := net.SplitHostPort(c.Listen)
	if err != nil {
		host, port = "", "8080"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	return c.Scheme() + "://" + net.JoinHostPort(host, port)
}

// LoopbackOnly reports whether a listen address (host:port) is reachable from
// this machine only: localhost, or a loopback IP address. An empty host, a
// wildcard, another address or a host name is not.
func LoopbackOnly(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	a, err := netip.ParseAddr(host)
	return err == nil && a.Unmap().IsLoopback()
}

// Validate reports whether the configuration is usable.
func (c Config) Validate() error {
	if c.Listen == "" {
		return errors.New("listen must not be empty")
	}
	if c.DataDir == "" {
		return errors.New("data_dir must not be empty")
	}
	if err := store.ValidateSources(c.PluginSources); err != nil {
		return err
	}
	if _, err := ParseTrustedProxies(c.TrustedProxies); err != nil {
		return err
	}
	if _, _, err := ParsePublicURL(c.PublicURL); err != nil {
		return err
	}
	if c.MetricsInterval < MinMetricsInterval {
		return fmt.Errorf("metrics_interval %v is too short (minimum %v)", c.MetricsInterval, MinMetricsInterval)
	}
	if c.MetricsBudget < MinMetricsBudget {
		return fmt.Errorf("metrics_budget %v is too small (minimum %v)", c.MetricsBudget, MinMetricsBudget)
	}
	if c.MetricsRetention1m < 0 || c.MetricsRetention1m > MaxRetention || c.MetricsRetention15m < 0 || c.MetricsRetention15m > MaxRetention {
		return fmt.Errorf("metrics_retention_1m and metrics_retention_15m must be between 0 and %v", MaxRetention)
	}
	if c.DiskHealthInterval < MinDiskHealthInterval || c.DiskHealthInterval > MaxDiskHealthInterval {
		return fmt.Errorf("disk_health_interval must be between %v and %v", MinDiskHealthInterval, MaxDiskHealthInterval)
	}
	if e := c.Updates.CheckEvery; e != 0 && !validUpdatesCheckEvery(e) {
		return fmt.Errorf("updates.check_every must be a whole number of minutes between %v and %v", MinUpdatesCheckEvery, MaxUpdatesCheckEvery)
	}
	if c.DiskHealthRetention < MinDiskHealthRetention || c.DiskHealthRetention > MaxRetention {
		return fmt.Errorf("disk_health_retention must be between %v and %v", MinDiskHealthRetention, MaxRetention)
	}
	if c.Prometheus.Enabled && len(c.Prometheus.Token) < MinMetricsTokenLength {
		return fmt.Errorf("prometheus.enabled needs a token of at least %d characters in REGULUS_PROMETHEUS_TOKEN (for example the output of `openssl rand -hex 32`), put it in /etc/regulus/regulus.env", MinMetricsTokenLength)
	}
	if err := c.Storage().Validate(); err != nil {
		return err
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("log.level %q is invalid (want debug, info, warn or error)", c.Log.Level)
	}
	switch c.Log.Format {
	case "text", "json":
	default:
		return fmt.Errorf("log.format %q is invalid (want text or json)", c.Log.Format)
	}
	if c.Failover.OutageTime < 0 || c.Failover.ReportWindow < 0 || c.Failover.HoldDown < 0 || c.Failover.FlapLimit < 0 || c.Failover.FlapWindow < 0 {
		return errors.New("failover timings and limits must not be negative")
	}
	return nil
}

// Load builds the configuration from args (the command-line flags without
// the program and subcommand names) and the environment. getenv is usually
// os.Getenv. Flag usage and parse errors are written to output.
func Load(args []string, getenv func(string) string, output io.Writer) (Config, error) {
	return LoadWith("hub", args, getenv, output, nil)
}

// LoadWith is Load for commands that take flags of their own besides the
// configuration ones: name is shown in the usage, and extra defines the other
// flags on the flag set before the arguments are parsed.
func LoadWith(name string, args []string, getenv func(string) string, output io.Writer, extra func(*flag.FlagSet)) (Config, error) {
	cfg := Default()

	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(output)
	if extra != nil {
		extra(fs)
	}
	path := fs.String("config", "", "path to the YAML configuration file (env REGULUS_CONFIG)")
	listen := fs.String("listen", "", "address of the dashboard and API, such as 127.0.0.1:8080 (env REGULUS_LISTEN)")
	publicURL := fs.String("public-url", "", "public address of the dashboard, such as https://hub.example.com, for passkeys (env REGULUS_PUBLIC_URL)")
	tlsCert := fs.String("tls-cert", "", "certificate file (PEM) to serve the dashboard over HTTPS, with --tls-key (env REGULUS_TLS_CERT)")
	tlsKey := fs.String("tls-key", "", "private key file (PEM) of --tls-cert (env REGULUS_TLS_KEY)")
	agentListen := fs.String("agent-listen", "", "address where remote agents connect, empty to disable (env REGULUS_AGENT_LISTEN)")
	dataDir := fs.String("data-dir", "", "directory for the hub data (env REGULUS_DATA_DIR)")
	builtinAgent := fs.Bool("builtin-agent", true, "run an agent inside the hub (env REGULUS_BUILTIN_AGENT)")
	metricsInterval := fs.Duration("metrics-interval", 0, "how often agents report metrics, for example 10s (env REGULUS_METRICS_INTERVAL)")
	pluginsDir := fs.String("plugins-dir", "", "directory of the plugins the hub runs; empty runs none (env REGULUS_PLUGINS_DIR)")
	logLevel := fs.String("log-level", "", "log level: debug, info, warn, error (env REGULUS_LOG_LEVEL)")
	logFormat := fs.String("log-format", "", "log format: text, json (env REGULUS_LOG_FORMAT)")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	file := *path
	if file == "" {
		file = getenv("REGULUS_CONFIG")
	}
	// Distinguish an explicit sslmode in the file or environment from an
	// omitted one, so Load() can default remote hosts to verify-full (#1042).
	cfg.Database.SSLMode = ""
	if file != "" {
		if err := loadFile(file, &cfg); err != nil {
			return Config{}, err
		}
	}

	setIfNotEmpty(&cfg.Listen, getenv("REGULUS_LISTEN"))
	setIfNotEmpty(&cfg.PublicURL, getenv("REGULUS_PUBLIC_URL"))
	setIfNotEmpty(&cfg.TLSCert, getenv("REGULUS_TLS_CERT"))
	setIfNotEmpty(&cfg.TLSKey, getenv("REGULUS_TLS_KEY"))
	setIfNotEmpty(&cfg.DataDir, getenv("REGULUS_DATA_DIR"))
	setIfNotEmpty(&cfg.AgentListen, getenv("REGULUS_AGENT_LISTEN"))
	setIfNotEmpty(&cfg.PluginsDir, getenv("REGULUS_PLUGINS_DIR"))
	if v := getenv("REGULUS_TRUSTED_PROXIES"); v != "" {
		cfg.TrustedProxies = nil
		for _, e := range strings.Split(v, ",") {
			if e = strings.TrimSpace(e); e != "" {
				cfg.TrustedProxies = append(cfg.TrustedProxies, e)
			}
		}
	}
	if v := getenv("REGULUS_BUILTIN_AGENT"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid configuration: REGULUS_BUILTIN_AGENT %q is not a boolean", v)
		}
		cfg.BuiltinAgent = b
	}
	for _, f := range []struct {
		env string
		to  **bool
	}{
		{"REGULUS_FEATURES_PLUGINS", &cfg.Features.Plugins},
		{"REGULUS_FEATURES_APPS", &cfg.Features.Apps},
		{"REGULUS_FEATURES_AUTOMATIONS", &cfg.Features.Automations},
	} {
		if v := getenv(f.env); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return Config{}, fmt.Errorf("invalid configuration: %s %q is not a boolean", f.env, v)
			}
			*f.to = &b
		}
	}
	if v := getenv("REGULUS_METRICS_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid configuration: REGULUS_METRICS_INTERVAL %q is not a duration (for example 10s)", v)
		}
		cfg.MetricsInterval = d
	}
	if v := getenv("REGULUS_METRICS_BUDGET"); v != "" {
		n, err := ParseSize(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid configuration: REGULUS_METRICS_BUDGET %q is not a size (for example 256MiB)", v)
		}
		cfg.MetricsBudget = n
	}
	for _, e := range []struct {
		env string
		to  *Retention
	}{{"REGULUS_METRICS_RETENTION_1M", &cfg.MetricsRetention1m}, {"REGULUS_METRICS_RETENTION_15M", &cfg.MetricsRetention15m}} {
		if v := getenv(e.env); v != "" {
			r, err := ParseRetention(v)
			if err != nil {
				return Config{}, fmt.Errorf("invalid configuration: %s %q is not a retention (for example 3d, or 0 to turn the tier off)", e.env, v)
			}
			*e.to = r
		}
	}
	if v := getenv("REGULUS_DISK_HEALTH_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid configuration: REGULUS_DISK_HEALTH_INTERVAL %q is not a duration (for example 1h)", v)
		}
		cfg.DiskHealthInterval = d
	}
	if v := getenv("REGULUS_DISK_HEALTH_RETENTION"); v != "" {
		r, err := ParseRetention(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid configuration: REGULUS_DISK_HEALTH_RETENTION %q is not a retention (for example 3650d)", v)
		}
		cfg.DiskHealthRetention = r
	}
	if v := getenv("REGULUS_UPDATES_CHECK"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid configuration: REGULUS_UPDATES_CHECK %q is not a boolean", v)
		}
		cfg.Updates.Check = b
	}
	if v := getenv("REGULUS_UPDATES_CHECK_EVERY"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || !validUpdatesCheckEvery(d) {
			return Config{}, fmt.Errorf("invalid configuration: REGULUS_UPDATES_CHECK_EVERY %q is not a whole number of minutes between %v and %v", v, MinUpdatesCheckEvery, MaxUpdatesCheckEvery)
		}
		cfg.Updates.CheckEvery = d
	}
	if v := getenv("REGULUS_UPDATES_APPLY"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid configuration: REGULUS_UPDATES_APPLY %q is not a boolean", v)
		}
		cfg.Updates.Apply = b
	}
	cfg.Updates.GitHubToken = strings.TrimSpace(getenv("REGULUS_UPDATES_GITHUB_TOKEN"))
	if v := getenv("REGULUS_PROMETHEUS_ENABLED"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid configuration: REGULUS_PROMETHEUS_ENABLED %q is not a boolean", v)
		}
		cfg.Prometheus.Enabled = b
	}
	cfg.Prometheus.Token = getenv("REGULUS_PROMETHEUS_TOKEN")
	setIfNotEmpty(&cfg.Database.Type, strings.ToLower(getenv("REGULUS_DATABASE_TYPE")))
	setIfNotEmpty(&cfg.Database.Host, getenv("REGULUS_DATABASE_HOST"))
	if v := getenv("REGULUS_DATABASE_PORT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, fmt.Errorf("invalid configuration: REGULUS_DATABASE_PORT %q is not a number", v)
		}
		cfg.Database.Port = n
	}
	setIfNotEmpty(&cfg.Database.Name, getenv("REGULUS_DATABASE_NAME"))
	setIfNotEmpty(&cfg.Database.User, getenv("REGULUS_DATABASE_USER"))
	setIfNotEmpty(&cfg.Database.SSLMode, strings.ToLower(getenv("REGULUS_DATABASE_SSLMODE")))
	setIfNotEmpty(&cfg.Database.SSLRootCert, getenv("REGULUS_DATABASE_SSLROOTCERT"))
	setIfNotEmpty(&cfg.Database.Schema, getenv("REGULUS_DATABASE_SCHEMA"))
	cfg.Database.Password = getenv("REGULUS_DATABASE_PASSWORD")
	setIfNotEmpty(&cfg.Log.Level, getenv("REGULUS_LOG_LEVEL"))
	setIfNotEmpty(&cfg.Log.Format, getenv("REGULUS_LOG_FORMAT"))

	// Flags win over everything else, but only when explicitly given.
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "listen":
			cfg.Listen = *listen
		case "public-url":
			cfg.PublicURL = *publicURL
		case "tls-cert":
			cfg.TLSCert = *tlsCert
		case "tls-key":
			cfg.TLSKey = *tlsKey
		case "agent-listen":
			cfg.AgentListen = *agentListen
		case "data-dir":
			cfg.DataDir = *dataDir
		case "builtin-agent":
			cfg.BuiltinAgent = *builtinAgent
		case "metrics-interval":
			cfg.MetricsInterval = *metricsInterval
		case "plugins-dir":
			cfg.PluginsDir = *pluginsDir
		case "log-level":
			cfg.Log.Level = *logLevel
		case "log-format":
			cfg.Log.Format = *logFormat
		}
	})

	if cfg.Database.SSLMode == "" {
		cfg.Database.SSLMode = storage.DefaultSSLMode(cfg.Database.Host)
	}
	cfg.Log.Level = strings.ToLower(cfg.Log.Level)
	cfg.Log.Format = strings.ToLower(cfg.Log.Format)
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

func loadFile(path string, cfg *Config) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read config file: %w", err)
	}
	// A file of zero bytes is what a write that died in the middle leaves, and
	// it would load as "all defaults": a relative data directory, so a new
	// database, a new secret key and a new CA. A file that holds only comments
	// is fine.
	if len(data) == 0 {
		return fmt.Errorf("config file %s is empty (a write that was interrupted?): restore it from a copy, or delete it to run on the defaults on purpose", path)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true) // reject typos instead of silently ignoring them
	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("parse config file %s: %w", path, err)
	}
	return nil
}

func setIfNotEmpty(dst *string, v string) {
	if v != "" {
		*dst = v
	}
}

// Agent is the configuration of a remote agent (`regulus agent`).
type Agent struct {
	// Hub is the address of the hub's agent listener, "host:port".
	Hub string `yaml:"hub"`
	// Token is the one-time enrollment token. It is only needed the first
	// time; once the agent is enrolled it is ignored.
	Token string `yaml:"token"`
	// CAFingerprint is the fingerprint of the hub's CA, shown with the token.
	// The agent only trusts a hub that has this CA.
	CAFingerprint string `yaml:"ca_fingerprint"`
	// DataDir holds the agent's key and certificates.
	DataDir string `yaml:"data_dir"`
	Log     Log    `yaml:"log"`
	// Updates lets the hub update this agent: the agent fetches the release the
	// hub offers and leaves it to the installer unit that runs as root
	// (regulus-agent-update.path, enabled by the installer). On its own the
	// setting does nothing.
	Updates bool `yaml:"updates"`
	// PluginsDir, when set, is the directory of the plugins this agent runs
	// (docs/plugins/runtime.md). Empty: no plugin is run.
	PluginsDir string `yaml:"plugins_dir"`
	// Workloads is the node-local opt-in to hosting container workloads (SEC-2);
	// off by default (SEC-1).
	Workloads bool `yaml:"workloads"`
	// Protection is the node-local opt-in to detecting the protection
	// managers (#762); off by default (SEC-1).
	Protection bool `yaml:"protection"`
	// AcceptPromotionAutonomously is the node-local opt-in allowing the active
	// hub to promote this node without a one-time token (#105, SEC-2). Off by
	// default (SEC-1) and changeable only on the node itself, never remotely.
	AcceptPromotionAutonomously bool `yaml:"accept_promotion_autonomously"`
	// PrivilegedActions is the node-local opt-in to privileged root-helper
	// operations (host repair, apt, power, #1007); off by default (SEC-1, SEC-2).
	PrivilegedActions bool `yaml:"privileged_actions"`
	// Smart is the node-local opt-in to reading S.M.A.R.T. disk health
	// through the unified root helper (#1012); off by default (SEC-1, SEC-2).
	Smart bool `yaml:"smart"`
	// EnrollOnly enrolls and exits without connecting. The installer uses it
	// to enroll as the service user before the service starts. Command line
	// only.
	EnrollOnly bool `yaml:"-"`
}

// DefaultAgent returns the built-in defaults of an agent.
func DefaultAgent() Agent {
	return Agent{DataDir: "agent-data", Log: Log{Level: "info", Format: "text"}}
}

// Validate reports whether the configuration is usable.
func (c Agent) Validate() error {
	if c.Hub == "" {
		return errors.New("hub must be the address of the hub's agent listener, such as hub.example:8443")
	}
	if _, _, err := net.SplitHostPort(c.Hub); err != nil {
		return fmt.Errorf("hub %q must be host:port, such as hub.example:8443", c.Hub)
	}
	if c.DataDir == "" {
		return errors.New("data_dir must not be empty")
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("log.level %q is invalid (want debug, info, warn or error)", c.Log.Level)
	}
	switch c.Log.Format {
	case "text", "json":
	default:
		return fmt.Errorf("log.format %q is invalid (want text or json)", c.Log.Format)
	}
	return nil
}

// LoadAgent builds the agent configuration like Load does for the hub: defaults,
// then the file, then the REGULUS_AGENT_* variables, then the flags.
func LoadAgent(args []string, getenv func(string) string, output io.Writer) (Agent, error) {
	cfg, err := LoadAgentRaw(args, getenv, output)
	if err != nil {
		return Agent{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Agent{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

// LoadAgentRaw reads the agent configuration from defaults, file, environment
// and flags without running Validate. The console and `regulus agent reset` use
// it so an agent whose hub: was cleared by a standard node reset still exposes
// its data_dir and other settings.
func LoadAgentRaw(args []string, getenv func(string) string, output io.Writer) (Agent, error) {
	cfg := DefaultAgent()

	fs := flag.NewFlagSet("agent", flag.ContinueOnError)
	fs.SetOutput(output)
	path := fs.String("config", "", "path to the YAML configuration file (env REGULUS_CONFIG)")
	hub := fs.String("hub", "", "address of the hub's agent listener, host:port (env REGULUS_AGENT_HUB)")
	token := fs.String("token", "", "one-time enrollment token, needed only the first time (env REGULUS_AGENT_TOKEN)")
	fingerprint := fs.String("ca-fingerprint", "", "fingerprint of the hub's CA, needed only the first time (env REGULUS_AGENT_CA_FINGERPRINT)")
	dataDir := fs.String("data-dir", "", "directory for the agent's key and certificates (env REGULUS_AGENT_DATA_DIR)")
	logLevel := fs.String("log-level", "", "log level: debug, info, warn, error (env REGULUS_LOG_LEVEL)")
	logFormat := fs.String("log-format", "", "log format: text, json (env REGULUS_LOG_FORMAT)")
	enrollOnly := fs.Bool("enroll-only", false, "enroll with the token, save the credentials and exit")
	pluginsDir := fs.String("plugins-dir", "", "directory of the plugins to run; empty runs none (env REGULUS_AGENT_PLUGINS_DIR)")
	if err := fs.Parse(args); err != nil {
		return Agent{}, err
	}
	cfg.EnrollOnly = *enrollOnly

	file := *path
	if file == "" {
		file = getenv("REGULUS_CONFIG")
	}
	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return Agent{}, fmt.Errorf("read config file: %w", err)
		}
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
			return Agent{}, fmt.Errorf("parse config file %s: %w", file, err)
		}
	}

	setIfNotEmpty(&cfg.Hub, getenv("REGULUS_AGENT_HUB"))
	setIfNotEmpty(&cfg.Token, getenv("REGULUS_AGENT_TOKEN"))
	setIfNotEmpty(&cfg.CAFingerprint, getenv("REGULUS_AGENT_CA_FINGERPRINT"))
	setIfNotEmpty(&cfg.DataDir, getenv("REGULUS_AGENT_DATA_DIR"))
	setIfNotEmpty(&cfg.PluginsDir, getenv("REGULUS_AGENT_PLUGINS_DIR"))
	if v := getenv("REGULUS_AGENT_UPDATES"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Agent{}, fmt.Errorf("invalid configuration: REGULUS_AGENT_UPDATES %q is not a boolean", v)
		}
		cfg.Updates = b
	}
	setIfNotEmpty(&cfg.Log.Level, getenv("REGULUS_LOG_LEVEL"))
	setIfNotEmpty(&cfg.Log.Format, getenv("REGULUS_LOG_FORMAT"))

	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "hub":
			cfg.Hub = *hub
		case "token":
			cfg.Token = *token
		case "ca-fingerprint":
			cfg.CAFingerprint = *fingerprint
		case "data-dir":
			cfg.DataDir = *dataDir
		case "plugins-dir":
			cfg.PluginsDir = *pluginsDir
		case "log-level":
			cfg.Log.Level = *logLevel
		case "log-format":
			cfg.Log.Format = *logFormat
		}
	})

	cfg.Log.Level = strings.ToLower(cfg.Log.Level)
	cfg.Log.Format = strings.ToLower(cfg.Log.Format)
	return cfg, nil
}

// ParsePublicURL checks a public_url and returns its origin (the scheme and
// the host, without a trailing slash) and its RP ID (the host without the
// port). Empty is valid and turns passkeys off. Passkeys only work in a
// secure context: HTTPS, or plain HTTP on localhost.
func ParsePublicURL(raw string) (origin, rpID string, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", nil
	}
	u, perr := url.Parse(raw)
	if perr != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", "", fmt.Errorf("public_url %q must be an address such as https://hub.example.com, with no path, query or user", raw)
	}
	host := u.Hostname()
	if host == "" {
		return "", "", fmt.Errorf("public_url %q must name a host, such as https://hub.example.com", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https":
	case "http":
		ip, ierr := netip.ParseAddr(host)
		if !strings.EqualFold(host, "localhost") && (ierr != nil || !ip.Unmap().IsLoopback()) {
			return "", "", fmt.Errorf("public_url %q must use https: passkeys work only in a secure context, and plain http only on localhost", raw)
		}
	default:
		return "", "", fmt.Errorf("public_url %q must start with https:// (or http:// on localhost)", raw)
	}
	return scheme + "://" + strings.ToLower(u.Host), strings.ToLower(host), nil
}

// ParseTrustedProxies turns the trusted_proxies entries (CIDR blocks such as
// 10.0.0.0/8, or single addresses such as 127.0.0.1 or ::1) into prefixes.
func ParseTrustedProxies(entries []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if p, err := netip.ParsePrefix(e); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(e)
		if err != nil {
			return nil, fmt.Errorf("trusted_proxies entry %q is not an address or a CIDR block (for example 127.0.0.1 or 10.0.0.0/8)", e)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}
