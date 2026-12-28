// plugins.go runs the hub's own plugins (plugins_dir, role hub) beside its
// servers and serves GET /api/plugins: the state of the hub's plugins and of
// the plugins each connected agent reports with its metrics, and announces
// their changes on the live stream ("plugins.changed"). See
// docs/plugins/runtime.md.

package hub

import (
	"context"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/plugin"
)

// HubPlugins is the state of the plugins the hub runs itself.
type HubPlugins struct {
	// Enabled is true when plugins_dir is set.
	Enabled bool
	// Isolation is the configured isolation mode ("systemd" or "none", #1129).
	Isolation string
	// Problem is why no plugin runs although Enabled (the directory cannot be
	// read); empty otherwise.
	Problem string
	Plugins []plugin.Status
}

// PluginSource reports the hub's plugins. *Hub implements it.
type PluginSource interface {
	HubPlugins() HubPlugins
}

// pluginRunner is the supervisor of the hub's plugins, nil while plugins are
// off.
type pluginRunner struct {
	sup *plugin.Supervisor

	mu      sync.Mutex
	problem string
}

// CallPlugin forwards a UI bridge operation to a running hub-side plugin.
func (h *Hub) CallPlugin(ctx context.Context, id, op string, params []byte) (data []byte, errCode, errMsg string, err error) {
	v := h.plugins.Load()
	if v == nil {
		return nil, codePluginOpUnavailable, "plugins are not running", nil
	}
	pr, ok := v.(*pluginRunner)
	if !ok || pr == nil || pr.sup == nil {
		return nil, codePluginOpUnavailable, "plugins are not running", nil
	}
	return pr.sup.Call(ctx, id, op, params)
}

// WithPluginSupervisor lets a test change the supervisor of the hub's plugins
// (shorter pauses and checks, a short socket directory) before it starts.
func WithPluginSupervisor(fn func(*plugin.Supervisor)) Option {
	return func(h *Hub) { h.pluginTune = fn }
}

// startPlugins runs the plugins of plugins_dir with the role hub until ctx
// ends. Each plugin is its own process with a clean environment (the
// database password and every other variable of the hub stay out), and
// nothing a plugin does reaches the hub: the supervisor only logs and counts.
// The returned function stops them and waits until they are gone.
func (h *Hub) startPlugins(ctx context.Context) (stop func()) {
	if h.cfg.PluginsDir == "" {
		return func() {}
	}
	h.pluginMu.Lock()
	h.pluginCtx = ctx
	h.pluginStop = h.launchPlugins(ctx)
	h.pluginMu.Unlock()
	return func() {
		h.pluginMu.Lock()
		stop := h.pluginStop
		h.pluginStop = func() {}
		h.pluginMu.Unlock()
		stop()
	}
}

// ReloadPlugins stops the hub's plugins and starts them again from the plugins
// directory, so that what the store installed, updated or removed is seen: the
// supervisor reads the directory once, when it starts. It does nothing while
// plugins are off or the hub is not running.
func (h *Hub) ReloadPlugins() {
	if h.cfg.PluginsDir == "" {
		return
	}
	h.pluginMu.Lock()
	defer h.pluginMu.Unlock()
	if h.pluginCtx == nil || h.pluginCtx.Err() != nil {
		return
	}
	h.pluginStop()
	h.pluginStop = h.launchPlugins(h.pluginCtx)
	h.agents.events.publish(hubPluginsChanged)
}

// launchPlugins starts a supervisor on the plugins directory and returns the
// function that stops it and waits until its plugins are gone.
func (h *Hub) launchPlugins(ctx context.Context) (stop func()) {
	sup := &plugin.Supervisor{
		Dir:         h.cfg.PluginsDir,
		RunDir:      filepath.Join(h.cfg.DataDir, "plugins-run"),
		DataDir:     filepath.Join(h.cfg.DataDir, "plugins-data"),
		Role:        plugin.RoleHub,
		CoreVersion: h.version,
		Isolation:   h.cfg.Plugins.Isolation,
		Log:         h.log.With("component", "plugins"),
		OnChange:    func() { h.agents.events.publish(hubPluginsChanged) },
	}
	if h.pluginTune != nil {
		h.pluginTune(sup)
	}
	r := &pluginRunner{sup: sup}
	h.plugins.Store(r)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := sup.Run(ctx); err != nil {
			h.log.Error("plugins are not running", "dir", h.cfg.PluginsDir, "err", err)
			r.mu.Lock()
			r.problem = err.Error()
			r.mu.Unlock()
			h.agents.events.publish(hubPluginsChanged)
		}
	}()
	h.log.Info("plugins enabled", "dir", h.cfg.PluginsDir)
	return func() { cancel(); <-done }
}

// HubPlugins returns the state of the hub's own plugins.
func (h *Hub) HubPlugins() HubPlugins {
	out := HubPlugins{Enabled: h.cfg.PluginsDir != "", Isolation: h.cfg.Plugins.Isolation, Plugins: []plugin.Status{}}
	r, _ := h.plugins.Load().(*pluginRunner)
	if r == nil {
		return out
	}
	out.Plugins = r.sup.Status()
	r.mu.Lock()
	out.Problem = r.problem
	r.mu.Unlock()
	return out
}

// pluginsEvent is "plugins.changed" on GET /api/stream: the plugins of the hub
// (source "hub") or of one agent (source "agent", with its id) changed state,
// restart count or last error, or appeared. It carries no state: the client
// reads GET /api/plugins again, which checks plugins.manage, or the pages of
// the plugins (GET /api/plugins/ui), which any signed-in user may read. A client also reads it again after a snapshot (a new or
// resumed stream may have missed events) and when an agent connects or
// disconnects (its plugins come and go with it).
type pluginsEvent struct {
	Type   string `json:"type"` // "plugins.changed"
	Source string `json:"source"`
	ID     string `json:"id,omitempty"`
}

var hubPluginsChanged = pluginsEvent{Type: "plugins.changed", Source: "hub"}

// pluginJSON is one plugin in GET /api/plugins.
type pluginJSON struct {
	ID        string     `json:"id"`
	Version   string     `json:"version"`
	State     string     `json:"state"`
	Restarts  int        `json:"restarts"`
	LastError string     `json:"last_error,omitempty"`
	Since     *time.Time `json:"since,omitempty"`
	// MemoryBytes is absent when not known, never 0 (UX-2, #603).
	MemoryBytes uint64 `json:"memory_bytes,omitempty"`
}

type hubPluginsJSON struct {
	Enabled   bool         `json:"enabled"`
	Isolation string       `json:"isolation,omitempty"`
	Problem   string       `json:"problem,omitempty"`
	Plugins   []pluginJSON `json:"plugins"`
}

type pluginsJSON struct {
	Hub hubPluginsJSON `json:"hub"`
}

func sinceJSON(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	t = t.UTC()
	return &t
}

// pluginsHandler serves GET /api/plugins: the state of the hub's plugins, to
// who holds plugins.manage (#1266).
// Plugins are installed on the hubs only (#496, #566): an agent runs none and
// reports none, so there is no list of agents' plugins; an older agent that still
// sends the report is ignored.
func pluginsHandler(src PluginSource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out := pluginsJSON{Hub: hubPluginsJSON{Plugins: []pluginJSON{}}}
		if src != nil {
			hp := src.HubPlugins()
			out.Hub.Enabled, out.Hub.Isolation, out.Hub.Problem = hp.Enabled, hp.Isolation, hp.Problem
			for _, st := range hp.Plugins {
				out.Hub.Plugins = append(out.Hub.Plugins, pluginJSON{
					ID: st.ID, Version: st.Version, State: st.State, Restarts: st.Restarts,
					LastError: st.LastError, Since: sinceJSON(st.Since), MemoryBytes: st.MemoryBytes,
				})
			}
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}
