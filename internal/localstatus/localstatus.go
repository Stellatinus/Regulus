// Package localstatus is the small channel between a running hub and the
// tools on the same machine (the console and `regulus status`): a Unix socket
// in the data directory, readable only by the user that runs the hub. It
// carries no login; the file permissions are the proof of who may ask. Besides
// the status it carries the console's requests for the move of the database
// (MigrationPath, Call); it does not move anything itself.
package localstatus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"time"
)

// SocketName is the file name of the socket inside the data directory.
const SocketName = "regulus.sock"

// SocketPath is where the hub of dataDir listens for local tools.
func SocketPath(dataDir string) string {
	return filepath.Join(dataDir, SocketName)
}

// Status is what a running hub reports about itself.
type Status struct {
	Version   string    `json:"version"`
	StartedAt time.Time `json:"started_at"`
	// Addr is where the dashboard is bound; AgentAddr where remote agents
	// connect, or "" while that is off.
	Addr      string `json:"addr"`
	AgentAddr string `json:"agent_addr,omitempty"`
	// CAFingerprint is what a new agent pins to trust this hub.
	CAFingerprint string `json:"ca_fingerprint,omitempty"`
	BuiltinAgent  bool   `json:"builtin_agent"`
	// SetupToken is the one-time token to create the first admin; it is
	// empty once the admin exists.
	SetupToken string  `json:"setup_token,omitempty"`
	Agents     []Agent `json:"agents"`
	// Database names the backend (never with a password); DatabaseProblem is
	// empty while the database answers.
	Database        string `json:"database,omitempty"`
	DatabaseProblem string `json:"database_problem,omitempty"`
	// PluginsEnabled is true when the hub has a plugins directory; Plugins
	// is the state of each plugin it runs, and PluginsProblem why none runs
	// (the directory cannot be read).
	PluginsEnabled bool     `json:"plugins_enabled,omitempty"`
	PluginsProblem string   `json:"plugins_problem,omitempty"`
	Plugins        []Plugin `json:"plugins,omitempty"`
	// CertSoonest is the certificate that ends first (the CA, the agent
	// listener's or an agent's); CertWarnings are the CA and agent
	// certificates that end within 90 days, soonest first. Both are empty
	// from a hub older than #245.
	CertSoonest  *Certificate  `json:"cert_soonest,omitempty"`
	CertWarnings []Certificate `json:"cert_warnings,omitempty"`
	// UpdateAvailable is the version of a newer release found at the last
	// check on the hub's channel, empty when there is none or the hub has
	// not checked (#71). Empty from a hub that does not send it.
	UpdateAvailable string `json:"update_available,omitempty"`
	// UpdateLowerFrom and UpdateLowerTo are the levels (stable, beta, alpha) of
	// the running hub and of that release when installing it would move the
	// hub to a less stable level (#487); empty otherwise, and from a hub that
	// does not send them.
	UpdateLowerFrom string `json:"update_lower_from,omitempty"`
	UpdateLowerTo   string `json:"update_lower_to,omitempty"`
	// Backup is the hub's scheduled backup state (#939), or nil from an older hub.
	Backup *BackupSummary `json:"backup,omitempty"`
}

// BackupSummary is the hub's scheduled backup state (#939).
type BackupSummary struct {
	Enabled bool       `json:"enabled"`
	Time    string     `json:"time,omitempty"`
	Next    *time.Time `json:"next,omitempty"`
	LastAt  *time.Time `json:"last_at,omitempty"`
	LastOK  bool       `json:"last_ok,omitempty"`
}

// Plugin is one plugin of the hub (docs/plugins/runtime.md).
type Plugin struct {
	ID        string    `json:"id"`
	Version   string    `json:"version"`
	State     string    `json:"state"`
	Restarts  int       `json:"restarts"`
	LastError string    `json:"last_error,omitempty"`
	Since     time.Time `json:"since,omitzero"`
}

// Certificate is one of the hub's certificates and when it ends.
type Certificate struct {
	// Kind is "ca", "listener" or "agent".
	Kind string `json:"kind"`
	// AgentID and Name are set for an agent's certificate.
	AgentID  string    `json:"agent_id,omitempty"`
	Name     string    `json:"name,omitempty"`
	NotAfter time.Time `json:"not_after"`
}

// Agent is a connected agent.
type Agent struct {
	ID            string    `json:"id"`
	Hostname      string    `json:"hostname,omitempty"`
	Version       string    `json:"version,omitempty"`
	Status        string    `json:"status"`
	LastHeartbeat time.Time `json:"last_heartbeat,omitzero"`
}

// Handler serves the status as JSON at /status. get receives the context of
// the request and must answer well within the client's timeout (FetchTimeout).
func Handler(get func(context.Context) Status) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(get(r.Context()))
	})
	return mux
}

// FetchTimeout is how long Fetch waits for the whole answer.
const FetchTimeout = 3 * time.Second

// Fetch asks the hub of dataDir for its status. The error is not nil when no
// hub is listening there.
func Fetch(ctx context.Context, dataDir string) (Status, error) {
	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", SocketPath(dataDir))
			},
		},
		Timeout: FetchTimeout,
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://hub/status", nil)
	if err != nil {
		return Status{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return Status{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Status{}, fmt.Errorf("the hub answered %s", resp.Status)
	}
	var st Status
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return Status{}, err
	}
	return st, nil
}

// MigrationPath is where the hub serves the database move to the console
// (#124): GET for the state; POST for start, and POST to /check, /cancel and
// /switch. The bodies are those of /api/database/migration.
const MigrationPath = "/migration"

// DisableAgentsPath is where the hub serves turning off remote agents to the
// console over the local socket (#1441).
const DisableAgentsPath = "/agents/disable"

// Call sends a JSON request to the hub of dataDir and decodes the JSON answer
// into out (when not nil). An answer that is not 2xx is an error carrying the
// hub's message; out is still filled from it, so the caller can read the
// checks of a refused start.
func Call(ctx context.Context, dataDir, method, path string, body, out any) error {
	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", SocketPath(dataDir))
			},
		},
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://hub"+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if out != nil {
		_ = json.Unmarshal(b, out)
	}
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("the hub answered %s", resp.Status)
	}
	return nil
}
