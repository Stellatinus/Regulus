package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/update"
)

const (
	AppAutoUpdateAutomationID      = "app-auto-update"
	AppAutoUpdateAutomationVersion = "1.0.0"
	AppAutoUpdatePermission        = "apps.update"

	EventAppsAutoUpdateConfigured = "apps_auto_update_configured"
	EventAppsAutoUpdateRun        = "apps_auto_update_run"
	EventAppsAutoUpdateNotice     = "apps_auto_update_notice"
)

// Codes of the answers of the automatic update routes.
const (
	codeAutoUpdateUnavailable          = "apps_auto_update_unavailable"
	codeAutoUpdateConfirmInstall       = "confirm_install_required"
	codeAutoUpdateInvalidWindow        = "invalid_window"
	codeAutoUpdateInvalidMinChannel    = "invalid_min_channel"
	codeAutoUpdateNotificationRequired = "notification_channel_required"
)

const autoUpdateNotYet = "automatic app updates are not available yet"

var (
	ErrAutoUpdateUnavailable          = errors.New(autoUpdateNotYet)
	ErrAutoUpdateConfirmInstall       = errors.New("confirm_install is required to install app-auto-update")
	ErrAutoUpdateBadWindow            = errors.New("invalid schedule window")
	ErrAutoUpdateBadMinChannel        = errors.New("invalid minimum stability channel")
	ErrAutoUpdateNotificationRequired = errors.New("at least one enabled and verified external notification channel is required")
)

// AppsAutoUpdateConfig holds which apps update automatically and when (#587).
type AppsAutoUpdateConfig struct {
	// Available is false while the hub cannot install the automation: the
	// feature then cannot be turned on.
	Available           bool     `json:"available"`
	NotificationReady   bool     `json:"notification_ready"`
	Apps                []string `json:"apps"`
	Window              string   `json:"window"` // "HH:MM"
	MinChannel          string   `json:"min_channel"`
	AutomationInstalled bool     `json:"automation_installed"`
	AutomationID        string   `json:"automation_id"`
	AutomationVersion   string   `json:"automation_version"`
	RequiredPermission  string   `json:"required_permission"`
}

// AppsAutoUpdateRequest updates automatic app update settings (#587).
type AppsAutoUpdateRequest struct {
	Apps           []string `json:"apps"`
	Window         string   `json:"window"`
	MinChannel     string   `json:"min_channel,omitempty"`
	ConfirmInstall bool     `json:"confirm_install,omitempty"`
}

// AppAutoUpdateCandidate describes a candidate app version for the engine guard (#587).
type AppAutoUpdateCandidate struct {
	AppID          string
	CurrentVersion string
	NewVersion     string
	CurrentChannel update.Channel
	NewChannel     update.Channel
	NewPermissions []string
	OldPermissions []string
}

// AppsAutoUpdateHooks integrates with automation installation and auditing.
type AppsAutoUpdateHooks struct {
	DB                 *storage.HubDB
	InstallAutomation  func(ctx context.Context, actor, id, version string) error
	HasVerifiedChannel func(ctx context.Context) (bool, error)
	Audit              func(ctx context.Context, actor, event, target, detail string)
}

// AppsAutoUpdateManager manages automatic app update selection, first-time
// automation installation warning, and engine update guards (#587).
// Selection and schedule are persisted in the replicated apps_auto_update table
// when DB is set (NODE-6).
type AppsAutoUpdateManager struct {
	mu                  sync.Mutex
	hooks               AppsAutoUpdateHooks
	apps                map[string]bool
	window              string
	minChannel          update.Channel
	automationInstalled bool
}

// NewAppsAutoUpdateManager creates a new AppsAutoUpdateManager.
func NewAppsAutoUpdateManager(hooks AppsAutoUpdateHooks) *AppsAutoUpdateManager {
	m := &AppsAutoUpdateManager{
		hooks:      hooks,
		apps:       make(map[string]bool),
		window:     "03:00",
		minChannel: update.Stable,
	}
	if hooks.DB != nil && hooks.DB.Read != nil {
		var appsJSON, win, minCh string
		var installed int
		if err := hooks.DB.Read.QueryRow(`SELECT apps_json, window_hhmm, automation_installed, min_channel FROM apps_auto_update WHERE id = 1`).Scan(&appsJSON, &win, &installed, &minCh); err == nil {
			var list []string
			if json.Unmarshal([]byte(appsJSON), &list) == nil {
				for _, id := range list {
					if id != "" {
						m.apps[id] = true
					}
				}
			}
			if validHHMM(win) {
				m.window = win
			}
			if ch := update.Channel(minCh); ch.Valid() {
				m.minChannel = ch
			}
			m.automationInstalled = installed != 0
		}
	}
	return m
}

// Get returns the current automatic update configuration.
func (m *AppsAutoUpdateManager) Get() AppsAutoUpdateConfig {
	m.mu.Lock()
	list := make([]string, 0, len(m.apps))
	for id := range m.apps {
		list = append(list, id)
	}
	sort.Strings(list)
	win := m.window
	minCh := string(m.minChannel)
	installed := m.automationInstalled
	m.mu.Unlock()

	notifyReady := true
	if m.hooks.HasVerifiedChannel != nil {
		ok, err := m.hooks.HasVerifiedChannel(context.Background())
		notifyReady = err == nil && ok
	}
	return AppsAutoUpdateConfig{
		Available:           m.hooks.InstallAutomation != nil,
		NotificationReady:   notifyReady,
		Apps:                list,
		Window:              win,
		MinChannel:          minCh,
		AutomationInstalled: installed,
		AutomationID:        AppAutoUpdateAutomationID,
		AutomationVersion:   AppAutoUpdateAutomationVersion,
		RequiredPermission:  AppAutoUpdatePermission,
	}
}

// Set updates the automatic app update list and schedule window (#587).
// Without an InstallAutomation hook only a request that changes nothing (the
// feature off) is accepted; any other gets ErrAutoUpdateUnavailable.
// Turning it on for the first time requires ConfirmInstall == true and installs
// app-auto-update atomically (if install fails, nothing is half-installed).
func (m *AppsAutoUpdateManager) Set(ctx context.Context, actor string, req AppsAutoUpdateRequest) (AppsAutoUpdateConfig, error) {
	if req.Window != "" && !validHHMM(req.Window) {
		return AppsAutoUpdateConfig{}, fmt.Errorf("%w: window must be HH:MM", ErrAutoUpdateBadWindow)
	}
	if req.MinChannel != "" && !update.Channel(req.MinChannel).Valid() {
		return AppsAutoUpdateConfig{}, fmt.Errorf("%w: min_channel must be alpha, beta, or stable", ErrAutoUpdateBadMinChannel)
	}
	if m.hooks.InstallAutomation == nil {
		cur := m.Get()
		if len(req.Apps) > 0 || (req.Window != "" && req.Window != cur.Window) || (req.MinChannel != "" && req.MinChannel != cur.MinChannel) {
			return AppsAutoUpdateConfig{}, ErrAutoUpdateUnavailable
		}
		return cur, nil // already off: nothing changes, nothing to audit
	}
	if len(req.Apps) > 0 && m.hooks.HasVerifiedChannel != nil {
		ok, err := m.hooks.HasVerifiedChannel(ctx)
		if err != nil || !ok {
			return AppsAutoUpdateConfig{}, ErrAutoUpdateNotificationRequired
		}
	}
	m.mu.Lock()
	needInstall := len(req.Apps) > 0 && !m.automationInstalled
	m.mu.Unlock()

	if needInstall {
		if !req.ConfirmInstall {
			return AppsAutoUpdateConfig{}, ErrAutoUpdateConfirmInstall
		}
		if err := m.hooks.InstallAutomation(ctx, actor, AppAutoUpdateAutomationID, AppAutoUpdateAutomationVersion); err != nil {
			return AppsAutoUpdateConfig{}, err
		}
	}

	m.mu.Lock()
	if needInstall {
		m.automationInstalled = true
	}
	next := make(map[string]bool, len(req.Apps))
	for _, id := range req.Apps {
		id = strings.TrimSpace(id)
		if id != "" {
			next[id] = true
		}
	}
	var changed []string
	if !maps.Equal(m.apps, next) {
		changed = append(changed, "apps")
	}
	m.apps = next
	if req.Window != "" && req.Window != m.window {
		changed = append(changed, "window")
		m.window = req.Window
	}
	if req.MinChannel != "" && update.Channel(req.MinChannel) != m.minChannel {
		changed = append(changed, "min_channel")
		m.minChannel = update.Channel(req.MinChannel)
	}
	if m.hooks.DB != nil && m.hooks.DB.Write != nil {
		list := make([]string, 0, len(m.apps))
		for id := range m.apps {
			list = append(list, id)
		}
		sort.Strings(list)
		appsJSON, _ := json.Marshal(list)
		installedInt := 0
		if m.automationInstalled {
			installedInt = 1
		}
		if tx, err := m.hooks.DB.Write.BeginTx(ctx, nil); err == nil {
			now := time.Now().UTC()
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO apps_auto_update (id, apps_json, window_hhmm, automation_installed, min_channel, updated_at)
				VALUES (1, ?, ?, ?, ?, ?)
				ON CONFLICT (id) DO UPDATE SET
					apps_json = excluded.apps_json,
					window_hhmm = excluded.window_hhmm,
					automation_installed = excluded.automation_installed,
					min_channel = excluded.min_channel,
					updated_at = excluded.updated_at
			`, string(appsJSON), m.window, installedInt, string(m.minChannel), now.Format(time.RFC3339Nano)); err == nil {
				_ = storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "apps_auto_update", map[string]any{"id": 1})
				_ = tx.Commit()
			} else {
				_ = tx.Rollback()
			}
		}
	}
	m.mu.Unlock()

	// Field names only, never values (SEC-12).
	if len(changed) > 0 && m.hooks.Audit != nil {
		m.hooks.Audit(ctx, actor, EventAppsAutoUpdateConfigured, AppAutoUpdateAutomationID, "fields: "+strings.Join(changed, ", "))
	}
	return m.Get(), nil
}

// CheckCandidate enforces the automatic app update guards of docs/apps.md (#587):
// - newer manifest version only (never an unchanged version digest)
// - never a less stable channel
// - never an update that asks for a new permission
//
// A refusal is audited as a notice. Allowing runs nothing, so it records no
// run: whoever applies the update does (EventAppsAutoUpdateRun).
func (m *AppsAutoUpdateManager) CheckCandidate(ctx context.Context, actor string, c AppAutoUpdateCandidate) (allowed bool, reason string) {
	curV, err1 := update.ParseVersion(c.CurrentVersion)
	newV, err2 := update.ParseVersion(c.NewVersion)
	if err1 != nil || err2 != nil || newV.Compare(curV) <= 0 {
		m.auditNotice(ctx, actor, c.AppID, "not_newer_version")
		return false, "only a newer manifest version can update automatically"
	}
	m.mu.Lock()
	minCh := m.minChannel
	m.mu.Unlock()
	if minCh == "" {
		minCh = update.Stable
	}
	if channelRank(c.NewChannel) < channelRank(minCh) {
		m.auditNotice(ctx, actor, c.AppID, "below_min_channel")
		return false, fmt.Sprintf("candidate channel %s is below minimum stability %s", c.NewChannel, minCh)
	}
	if channelRank(c.NewChannel) < channelRank(c.CurrentChannel) {
		m.auditNotice(ctx, actor, c.AppID, "less_stable_channel")
		return false, "cannot automatically switch to a less stable channel"
	}
	oldPerms := make(map[string]bool, len(c.OldPermissions))
	for _, p := range c.OldPermissions {
		oldPerms[p] = true
	}
	for _, p := range c.NewPermissions {
		if !oldPerms[p] {
			m.auditNotice(ctx, actor, c.AppID, "new_permission_required")
			return false, "update requests a new permission and requires manual approval"
		}
	}
	return true, ""
}

func (m *AppsAutoUpdateManager) auditNotice(ctx context.Context, actor, appID, reason string) {
	if m.hooks.Audit != nil {
		m.hooks.Audit(ctx, actor, EventAppsAutoUpdateNotice, appID, "reason: "+reason)
	}
}

func channelRank(ch update.Channel) int {
	switch ch {
	case update.Stable, "":
		return 3
	case update.Beta:
		return 2
	case update.Alpha:
		return 1
	default:
		return 0
	}
}

func validHHMM(s string) bool {
	if len(s) != 5 || s[2] != ':' {
		return false
	}
	hh := (s[0]-'0')*10 + (s[1] - '0')
	mm := (s[3]-'0')*10 + (s[4] - '0')
	return s[0] >= '0' && s[0] <= '2' && s[1] >= '0' && s[1] <= '9' &&
		s[3] >= '0' && s[3] <= '5' && s[4] >= '0' && s[4] <= '9' &&
		hh <= 23 && mm <= 59
}

func appsAutoUpdateGetHandler(m *AppsAutoUpdateManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m == nil {
			writeJSONErrorCode(w, http.StatusServiceUnavailable, autoUpdateNotYet, codeAutoUpdateUnavailable)
			return
		}
		writeJSONBody(w, http.StatusOK, m.Get())
	}
}

func appsAutoUpdatePutHandler(m *AppsAutoUpdateManager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m == nil {
			writeJSONErrorCode(w, http.StatusServiceUnavailable, autoUpdateNotYet, codeAutoUpdateUnavailable)
			return
		}
		var req AppsAutoUpdateRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
			writeJSONErrorCode(w, http.StatusBadRequest, "invalid JSON", codeInvalidJSON)
			return
		}
		user, _ := auth.UserFrom(r.Context())
		cfg, err := m.Set(r.Context(), user.Username, req)
		switch {
		case err == nil:
			writeJSONBody(w, http.StatusOK, cfg)
		case errors.Is(err, ErrAutoUpdateUnavailable):
			writeJSONErrorCode(w, http.StatusServiceUnavailable, autoUpdateNotYet, codeAutoUpdateUnavailable)
		case errors.Is(err, ErrAutoUpdateConfirmInstall):
			writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeAutoUpdateConfirmInstall)
		case errors.Is(err, ErrAutoUpdateNotificationRequired):
			writeJSONErrorCode(w, http.StatusConflict, err.Error(), codeAutoUpdateNotificationRequired)
		case errors.Is(err, ErrAutoUpdateBadWindow):
			writeJSONErrorCode(w, http.StatusBadRequest, err.Error(), codeAutoUpdateInvalidWindow)
		case errors.Is(err, ErrAutoUpdateBadMinChannel):
			writeJSONErrorCode(w, http.StatusBadRequest, err.Error(), codeAutoUpdateInvalidMinChannel)
		default:
			writeJSONError(w, http.StatusBadGateway, err.Error())
		}
	}
}
