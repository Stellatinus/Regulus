// hub.go builds and runs the Hub. Reading order: Hub and its Options, New (opens
// the database, builds the services), Serve (starts everything and runs HTTP),
// serveAgents (the TLS listener for remote agents), startBuiltinAgent, then the
// accessors the API uses, and at the end the HTTP route table (Deps,
// apiRoutes, NewHandler). See docs/code-map.md.

package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"

	"github.com/CodexCircle/Regulus/internal/agent"
	"github.com/CodexCircle/Regulus/internal/alerts"
	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/automation"
	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/fleet"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/hostsync"
	"github.com/CodexCircle/Regulus/internal/inproc"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/nodessh"
	"github.com/CodexCircle/Regulus/internal/notify"
	"github.com/CodexCircle/Regulus/internal/pki"
	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/storage"
	pluginstore "github.com/CodexCircle/Regulus/internal/store"
	"github.com/CodexCircle/Regulus/internal/update"
)

// ReleaseRepo is the repository the hub reads releases from.
const ReleaseRepo = update.Repository

const shutdownTimeout = 10 * time.Second

// Hub is a running-capable hub instance: its configuration, database, UI and
// the agents connected to it.
type Hub struct {
	cfg config.Config
	log *slog.Logger
	db  *sql.DB // store.Write
	// history writes the completed metrics buckets to the database (#405).
	history *metricsHistory
	// alerts decides when something is a problem somebody should hear about
	// (#404, alerts.go); alertEvery is how often it looks.
	alerts *alerts.Engine
	// notifier delivers the messages of the alerts by email and webhook
	// (#414); notifyStore keeps its channels.
	notifier *notify.Dispatcher
	// relay is the door apps and nodes publish notifications through (#729).
	relay       *NotificationRelay
	notifyOpts  []notify.Option
	notifyStore *notify.Store
	alertEvery  time.Duration
	// changeHostOptions is WithHostOptions.
	changeHostOptions func(*hostsync.Options)
	// nodessh keeps the SSH keys the nodes handed over; term is the SSH
	// terminal (nodessh.go, terminal.go).
	nodessh *nodessh.Store
	term    *terminalService
	// store holds the database pools; unlockDir releases the lock of the
	// data directory (see lockDataDir). Close does both.
	store     *storage.HubDB
	unlockDir func()
	closeOnce sync.Once
	closeErr  error

	dbState dbHealth
	// maint is set while the hub moves its database (#124); migration is
	// that move (dbmigrate_api.go).
	maint     atomic.Bool
	migration migrationJob
	// stats are the counters of GET /metrics (#389).
	stats *Stats
	// demoted is set when another hub took the active-hub lock of the
	// database (#344); stopTimers ends the timers that must run in one place.
	demoted atomic.Bool
	// fence is set when a verified announcement said that another hub is
	// active at a higher term (fence.go); fenceMu guards fenceTerm and the
	// writes of both.
	fence     atomic.Pointer[fenceTarget]
	fenceMu   sync.Mutex
	fenceTerm uint64
	// dbChecking is set while a check of the database asked for from the
	// dashboard runs (dbcheck_api.go): one at a time.
	dbChecking atomic.Bool
	timersMu   sync.Mutex
	stopTimers context.CancelFunc
	// serveCtx is the context of Serve: the timers are started under it, and
	// again after a demotion that ended (#356). timersWG waits for them.
	serveCtx      context.Context
	timersRunning bool
	timersWG      sync.WaitGroup
	ui            fs.FS

	version   string
	startedAt time.Time
	auth      *auth.Service
	fleet     *fleet.Service
	updates   *update.Manager
	rollout   *rolloutState
	apt       *aptState       // refresh and upgrade of the servers' packages (apt.go)
	power     *powerState     // the stops asked for from the node window (power.go)
	inv       *inventoryState // the refreshes of the inventory waiting for a snapshot (inventory.go)
	osRelease osReleaseRuns   // the release checks running (osrelease.go)
	updateSrc update.Source   // nil: the GitHub releases of ReleaseRepo
	updateVer update.Verifier // nil: the Sigstore signature of the release workflow
	agentAddr atomic.Value    // string: where the agent listener is bound, once it is
	listener  listenerState   // the agent listener, started by Serve or from the dashboard
	agents    *agentServer
	cluster   *clusterRegistry
	seen      *seenRecorder     // writes agent presence off the handshake path
	transport *inproc.Transport // lets the built-in agent reach the hub without a network port
	plugins   atomic.Value      // *pluginRunner while plugins_dir is set and Serve runs
	// pluginStore is the read side of the plugin store (internal/store).
	pluginStore *pluginstore.Service
	// pluginTune, if set, changes the plugin supervisor before it starts
	// (tests).
	pluginTune func(*plugin.Supervisor)
	// pluginMu guards pluginCtx and pluginStop, which ReloadPlugins replaces
	// when the store changes the plugins directory.
	pluginMu   sync.Mutex
	pluginCtx  context.Context
	pluginStop func()
	// pluginPinsMu serializes the pins setting (#517).
	pluginPinsMu sync.Mutex
	// apps is the Apps page's service (internal/apps).
	apps             *apps.Service
	appTokens        *apps.TokenStore
	appAPI           *appAPIState
	automations      *automation.Store
	automationEngine *automation.Engine
	// appsOps is the state of the runtime install of each node (#796), shared
	// by the hub's own service and the per-request services of remote nodes.
	appsOps      *apps.Ops
	appsPolicyMu sync.Mutex
	appsBusy     atomic.Bool
	featuresMu   sync.Mutex
	// pluginInstaller installs, updates and removes plugins (internal/store).
	pluginInstaller *pluginstore.Installer
	// updatePolicyFile is where the hub reads the update policy to check a
	// version before it downloads or asks (#378); empty means the default, a
	// test sets another.
	updatePolicyFile string

	// listenerCertEnd is when the current certificate of the agent listener
	// ends (time.Time), zero while the listener is off.
	listenerCertEnd atomic.Value
	certLog         certLogState // the daily warning about certificates that end soon

	// agentKeepalive is the policy of the agent listener: how often a client
	// may ping (protocol.KeepaliveMinTime) and how soon the hub pings a silent
	// one (protocol.HubKeepaliveTime). Tests shorten it.
	agentKeepalive agentKeepalive
	// agentServerTune, if set, registers more services on the agent listener
	// before it serves (tests: a dummy unary call, #244).
	agentServerTune  func(*grpc.Server)
	promotionTokens  *promotionTokenStore
	oob              *OOBManager
	promote          *PromoteManager
	appSettings      AppSettingsStore
	appsAutoUpdate   *AppsAutoUpdateManager
	appUpdateMu      sync.Mutex
	seenAppUpdates   map[string]string
	failover         *FailoverDetector
	failoverVerifier *FailoverReportVerifier

	// The hub's own backups (#651, backup_schedule.go): backupSem lets one
	// backup or restore run at a time; restartReq asks Serve to stop for the
	// restore mode (ErrRestart). backupTick is how often the schedule looks,
	// restartDelay how long the hub waits before it stops, and
	// backupWorkFactor the scrypt work factor of kept backups (0: age's
	// default; tests lower them).
	backupSem        chan struct{}
	restartReq       chan struct{}
	backupTick       time.Duration
	restartDelay     time.Duration
	backupWorkFactor int
}

// tuneStorage, if set, changes the database settings before New opens the
// database (tests: REGULUS_TEST_ONE_CONNECTION, see dbtest_test.go).
var tuneStorage func(*storage.Config)

// Option customizes a Hub.
type Option func(*Hub)

// withNotifyOptions changes how messages are delivered (tests set the roots to
// trust and the waits between tries).
func withNotifyOptions(o ...notify.Option) Option {
	return func(h *Hub) { h.notifyOpts = append(h.notifyOpts, o...) }
}

// WithVersion sets the release version of the hub, reported by the built-in
// agent.
func WithVersion(version string) Option {
	return func(h *Hub) { h.version = version }
}

// WithUpdateSource replaces the place the hub looks for new releases. Mostly
// useful in tests.
func WithUpdateSource(src update.Source) Option {
	return func(h *Hub) { h.updateSrc = src }
}

// WithUpdateVerifier replaces the check of the signature of downloaded
// releases. Only for tests: a hub without it never trusts an unsigned release.
func WithUpdateVerifier(v update.Verifier) Option {
	return func(h *Hub) { h.updateVer = v }
}

// withSeenFlush sets how often the connected agents are recorded as seen
// (tests).
func withSeenFlush(every time.Duration) Option {
	return func(h *Hub) { h.seen.every = every }
}

// WithAgentIntervals sets the heartbeat and metrics intervals the hub asks
// agents to use. Mostly useful in tests.
func WithAgentIntervals(heartbeat, metrics time.Duration) Option {
	return func(h *Hub) {
		h.agents.heartbeatInterval = heartbeat
		h.agents.metricsInterval = metrics
	}
}

// New locks the data directory (a second hub on it fails at once with
// ErrAlreadyRunning), opens the database (applying migrations) and returns a
// Hub that serves the dashboard from ui. Call Close when done.
func New(ctx context.Context, cfg config.Config, log *slog.Logger, ui fs.FS, opts ...Option) (*Hub, error) {
	// One data directory, one hub: the lock comes before anything in the
	// directory is touched (the database, its migrations, the secret, the
	// local socket).
	unlockDir, err := lockDataDir(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	sc := cfg.Storage()
	if tuneStorage != nil {
		tuneStorage(&sc)
	}
	store, err := storage.OpenHub(ctx, sc)
	if err != nil {
		unlockDir()
		return nil, fmt.Errorf("storage: %w", err)
	}
	fail := func(err error) (*Hub, error) {
		_ = store.Close()
		unlockDir()
		return nil, err
	}
	db := store.Write
	log.Info("database ready", "backend", cfg.Storage().Describe())

	secret, err := auth.LoadOrCreateSecret(cfg.DataDir)
	if err != nil {
		return fail(fmt.Errorf("hub secret: %w", err))
	}
	proxies, err := config.ParseTrustedProxies(cfg.TrustedProxies)
	if err != nil {
		return fail(err)
	}
	passkeyOrigin, passkeyRPID, err := config.ParsePublicURL(cfg.PublicURL)
	if err != nil {
		return fail(err)
	}
	// The terminal closes at once when a login session ends or a permission
	// changes; the service is made a moment later, so the hook checks for it.
	var term *terminalService
	authn, err := auth.New(ctx, db, log, auth.WithReadDB(store.Read), auth.WithSecret(secret), auth.WithTrustedProxies(proxies),
		auth.WithPublicURL(passkeyOrigin, passkeyRPID),
		auth.WithRevocations(func(r auth.Revocation) { term.revoke(r) }))
	if err != nil {
		return fail(err)
	}

	ca, err := pki.LoadOrCreate(filepath.Join(cfg.DataDir, "pki"), time.Now())
	if err != nil {
		return fail(fmt.Errorf("certificate authority: %w", err))
	}

	h := &Hub{
		cfg:             cfg,
		auth:            authn,
		fleet:           fleet.New(db, ca, authn).ReadFrom(store.Read),
		log:             log,
		db:              db,
		store:           store,
		unlockDir:       unlockDir,
		ui:              ui,
		agents:          newAgentServer(log),
		cluster:         newClusterRegistry(store),
		promotionTokens: newPromotionTokenStore(),
		stats:           &Stats{},
		transport:       inproc.New(),
		startedAt:       time.Now(),
		agentKeepalive:  defaultAgentKeepalive(),
		backupSem:       make(chan struct{}, 1),
		restartReq:      make(chan struct{}, 1),
		backupTick:      time.Minute,
		restartDelay:    time.Second,
	}
	h.agents.clusterState = func(agentID string) (string, bool, uint64, []*agentv1.HubEndpoint) {
		return h.cluster.stateFor(context.Background(), agentID)
	}
	h.agents.onManagerRevert = func(agentID string, ev *agentv1.ManagerRevertEvent) bool {
		if ev.GetError() != "" && h.auth != nil {
			return h.auth.RecordChecked(context.Background(), "agent:"+agentID, "manager_revert_failed", ev.GetManager(), "change_id="+ev.GetChangeId()) == nil
		}
		return true
	}
	h.agents.protection = newProtectionStore(db)
	// Presence is written by a goroutine of its own, never on the agent's
	// handshake (see seen.go).
	h.seen = newSeenRecorder(log, h.agents.agents, func(info AgentInfo, at time.Time) seenWrite {
		return func(ctx context.Context) error {
			sys := info.System
			return h.fleet.Seen(ctx, info.ID, info.Version, sys.GetHostname(), sys.GetOsVersion(), at)
		}
	})
	h.agents.stats = h.stats
	h.term = newTerminalService(h)
	term = h.term
	h.agents.sshEnrolled = h.storeSSHEnrolled
	h.agents.sshOff = func(ctx context.Context, agentID string) {
		h.dropSSHKey(ctx, agentID, "the node reported SSH access off")
	}
	h.agents.gone = func(agentID string) {
		h.term.closeAgent(agentID, closeNodeGone)
		h.seen.put("disks-gone/"+agentID, func(ctx context.Context) error { return h.releaseContested(ctx, agentID) })
	}
	h.seen.onWrite = func(took time.Duration, err error) {
		if err == nil {
			h.stats.dbWrite(took)
		}
	}
	h.agents.seen = h.seen.seen
	h.agents.background = h.seen.put
	h.inv = newInventoryState()
	h.agents.inventory = h.onInventory
	h.agents.disks = func(agentID string, disks []*agentv1.PhysicalDisk, at time.Time) {
		h.seen.put("disks/"+agentID, func(ctx context.Context) error { return h.recordDisks(ctx, agentID, disks, at) })
	}
	h.agents.smart = func(agentID string, rep *agentv1.SmartReport, at time.Time) {
		h.seen.put("smart/"+agentID, func(ctx context.Context) error { return h.recordSmart(ctx, agentID, rep, at) })
	}
	h.agents.diskUsage = func(agentID string, rep *agentv1.DiskUsageReport, at time.Time) {
		h.seen.put("diskusage/"+agentID, func(ctx context.Context) error { return h.recordDiskUsage(ctx, agentID, rep, at) })
	}
	if cfg.MetricsInterval > 0 {
		h.agents.metricsInterval = cfg.MetricsInterval
	}
	h.history = newMetricsHistory(db, log, cfg.MetricsRetention1m.Duration(), cfg.MetricsRetention15m.Duration())
	h.agents.history = h.history
	h.agents.renew = func(ctx context.Context, who pki.Identity, csrDER []byte) (fleet.Renewed, error) {
		return h.fleet.Renew(ctx, who.ID, who.Serial, who.NotAfter, who.Legacy, csrDER)
	}
	h.agents.pairReplication = h.pairReplication
	h.appSettings = NewHubAppSettingsStore(h, h.pluginStore, db, h.auth.Record)
	h.appsAutoUpdate = NewAppsAutoUpdateManager(AppsAutoUpdateHooks{
		DB: store,
		HasVerifiedChannel: func(ctx context.Context) (bool, error) {
			if h.notifyStore == nil {
				return false, nil
			}
			return h.notifyStore.HasVerifiedExternalChannel(ctx)
		},
		InstallAutomation: func(ctx context.Context, actor, id, _ string) error {
			if h.automations == nil {
				return nil
			}
			if list, err := h.automations.List(ctx); err == nil {
				for _, rec := range list {
					if rec.Definition.ID == id {
						return nil
					}
				}
			}
			_, err := h.automations.Create(ctx, actor, automation.Definition{
				Version:   1,
				ID:        id,
				Name:      "Automatic app updates",
				Node:      "local",
				Trigger:   automation.Trigger{Kind: "schedule.daily", Param: "03:00"},
				Condition: automation.Condition{Kind: "always"},
				Actions:   []automation.Action{{Kind: "apps.update", Node: "local"}},
			})
			return err
		},
		Audit: func(ctx context.Context, actor, event, target, detail string) {
			h.auth.Record(ctx, actor, event, target, detail)
		},
	})
	h.oob = NewOOBManager(OOBHooks{
		DB:   store,
		Auth: authn,
		HubID: func() string {
			if st, ok, err := noderole.NewStore(h.cfg.DataDir).Load(); err == nil && ok && st.SelfHubID != "" {
				return st.SelfHubID
			}
			return BuiltinAgentID
		},
		Term: func() uint64 {
			_, _, term, _ := h.cluster.stateFor(context.Background(), BuiltinAgentID)
			return term
		},
		Execute: func(ctx context.Context, actor, cmd, _ string, term uint64) (string, error) {
			switch cmd {
			case "status":
				return fmt.Sprintf("term=%d", term), nil
			case "ack":
				return "acknowledged", nil
			case "override":
				if h.failover == nil {
					return "", errors.New("failover detector not configured")
				}
				if dec, ok := h.FailoverManualOverride(ctx, time.Now(), actor); !ok {
					return "", fmt.Errorf("override refused: %s", dec.Reason)
				}
				return "override accepted", nil
			case "failback":
				if h.failover == nil {
					return "", errors.New("failover detector not configured")
				}
				return "failback confirmed", nil
			case "cancel-promotion":
				return "no pending promotion", nil
			case "fence":
				if h.failover == nil {
					return "", errors.New("failover detector not configured")
				}
				return "fence recorded", nil
			default:
				return "", fmt.Errorf("unknown command %q", cmd)
			}
		},
		Audit: func(ctx context.Context, actor, event, target, detail string) {
			h.auth.Record(ctx, actor, event, target, detail)
		},
	})
	h.promote = NewPromoteManager(PromoteHooks{
		DB:   store,
		Auth: authn,
		LookupNode: func(agentID string) (string, noderole.Role, bool, bool) {
			online := false
			for _, info := range h.agents.agents() {
				if info.ID == agentID {
					online = true
					break
				}
			}
			roleStr, _, _, _ := h.cluster.stateFor(context.Background(), agentID)
			role := noderole.Role(roleStr)
			if list, err := h.fleet.Agents(context.Background()); err == nil {
				for _, srv := range list {
					if srv.ID == agentID {
						name := srv.Name
						if name == "" {
							name = srv.ID
						}
						return name, role, online, true
					}
				}
			}
			if online || agentID == BuiltinAgentID {
				return agentID, role, online, true
			}
			return "", "", false, false
		},
		CountHubs: func() int {
			var count int
			if err := store.Read.QueryRowContext(context.Background(),
				`SELECT COUNT(*) FROM cluster_nodes WHERE role IN ('hub', 'hub-redundant')`,
			).Scan(&count); err == nil && count > 0 {
				return count
			}
			return 1
		},
		ApplyRole: func(ctx context.Context, agentID string, target noderole.Role, _ bool, oldHubRole string) error {
			if err := h.SetNodeClusterRole(ctx, agentID, target, false); err != nil {
				return err
			}
			if target == noderole.RoleHub {
				_, _, term, _ := h.cluster.stateFor(ctx, BuiltinAgentID)
				if err := h.SetNodeClusterRole(ctx, BuiltinAgentID, noderole.Role(oldHubRole), false); err != nil {
					return err
				}
				if err := h.SetClusterState(ctx, term+1, nil); err != nil {
					return err
				}
			}
			return nil
		},
		Audit: func(ctx context.Context, actor, event, target, detail string) {
			h.auth.Record(ctx, actor, event, target, detail)
		},
	})
	h.agents.promote = h.promote
	engine, err := alerts.New(ctx, db, log, h.alertLog())
	if err != nil {
		return fail(err)
	}
	h.alerts, h.alertEvery = engine, alertEvery
	if h.notifyStore, err = notify.NewStore(db, secret); err != nil {
		return fail(err)
	}
	if h.nodessh, err = nodessh.NewStore(db, secret); err != nil {
		return fail(err)
	}
	h.nodessh.ReadFrom(store.Read)
	if cfg.MetricsBudget > 0 {
		h.agents.metrics.budget = int64(cfg.MetricsBudget)
	}
	for _, opt := range opts {
		opt(h)
	}
	h.notifier = notify.NewDispatcher(h.notifyStore, log, append([]notify.Option{
		notify.OnFailure(h.recordDeliveryFailure),
		notify.WithPluginDeliverer(h.deliverPluginChannel),
		notify.WithQuietCheck(h.isQuietForChannel),
	}, h.notifyOpts...)...)
	h.seen.start()
	h.agents.hubVersion = h.version
	ver := h.updateVer
	if ver == nil {
		ver = &update.SigstoreVerifier{Trust: update.PublicTrustReporting(filepath.Join(cfg.DataDir, "tuf"), h.noteTrust)}
	}
	src := h.updateSrc
	if src == nil {
		src = &update.GitHubSource{Repo: ReleaseRepo, UserAgent: "regulus-hub/" + h.version, Token: cfg.Updates.GitHubToken}
	}
	applyDir := ""
	if cfg.Updates.Apply {
		applyDir = update.ApplyDir(cfg.DataDir)
	}
	h.rollout = newRolloutState()
	h.apt = newAptState()
	h.power = newPowerState()
	h.agents.connChanged = h.powerConnChanged
	h.agents.connFailed = h.noteConnFailure
	if err := h.loadPower(ctx); err != nil {
		return fail(err)
	}
	stager := &update.Stager{
		Dir:      filepath.Join(cfg.DataDir, "updates"),
		Verifier: ver,
	}
	if _, ok := update.ParseBuildVersion(h.version); ok {
		stager.Keep = h.version
	}
	h.agents.files = stager
	h.agents.tuf = &update.TufMirror{}
	h.updates = update.New(update.Options{
		ApplyDir:   applyDir,
		Postgres:   cfg.Storage().IsPostgres(),
		DB:         db,
		ReadDB:     store.Read,
		Log:        log.With("component", "updates"),
		Source:     src,
		Stager:     stager,
		Verifier:   ver,
		Audit:      authn,
		Version:    h.version,
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
		Enabled:    cfg.Updates.Check,
		CheckEvery: cfg.Updates.CheckEvery,
		// The helper's policy, read here only to spare a download and a request
		// it would refuse (#378). The file is meant to be readable by the hub's
		// user; when it is not (root-only, or it does not parse) the hub judges
		// nothing and the helper decides.
		Policy: func() (update.Policy, bool) {
			path := h.updatePolicyFile
			if path == "" {
				path = update.PolicyFile
			}
			p, err := update.LoadPolicy(path, false)
			return p, err == nil
		},
		// The pre-update backup (#651): before the request for the helper.
		BeforeApply: h.preUpdateBackup,
		// What an update from the dashboard leaves behind: units of the new
		// version that the package did not put on this machine (#254).
		HostDrift: func() update.HostDrift {
			o := h.hostOptions()
			d := hostsync.UnitDrift(o)
			out := update.HostDrift{Differ: d.Differ, Missing: d.Missing}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			for _, it := range hostsync.Check(ctx, o) {
				if it.Problem() {
					out.Items = append(out.Items, update.HostItem{ID: it.ID, Kind: it.Kind, Name: it.Name, Status: it.Status, Fixable: it.Fixable})
					if it.ID == hostsync.SettingDataDir {
						out.ApplyBlocked = update.ApplyBlockedDataDir
						if it.Status == hostsync.StatusUnsafe {
							out.ApplyBlocked = update.ApplyBlockedDataDirUnsafe
						}
					}
				}
			}
			return out
		},
	})
	h.pluginStore = pluginstore.New(pluginstore.Options{
		Sources:    append(pluginstore.DefaultSources(), cfg.PluginSources...),
		AppSources: pluginstore.DefaultAppSources(),
		// What the Apps page has installed across the hub and connected servers
		// (#892, #845); h.apps is set below, before the first request arrives.
		InstalledAppsFleet: h.AppsInstallSummary,
		InstalledApps: func() map[string]string {
			m := map[string]string{}
			if h.apps == nil {
				return m
			}
			for _, a := range h.apps.Overview(context.Background()).Apps {
				m[a.ID] = a.Version
			}
			return m
		},
		Verifier: pluginstore.SigstoreVerifier{},
		HubChannel: func(ctx context.Context) update.Channel {
			if s, err := h.updates.Settings(ctx); err == nil && s.Channel.Valid() {
				return s.Channel
			}
			return update.Stable
		},
		Env: func() pluginstore.Env {
			v, ok := update.ParseBuildVersion(h.version)
			return pluginstore.Env{Hub: v, HubKnown: ok, Machine: pluginstore.Machine{OS: runtime.GOOS, Arch: runtime.GOARCH}}
		},
		// What is on disk, not what the supervisor runs: a plugin with only a
		// ui component never runs, and is installed all the same.
		Installed: func() map[string]pluginstore.InstalledInfo {
			m := map[string]pluginstore.InstalledInfo{}
			pins, _ := h.pluginPins(context.Background())
			for _, p := range plugin.ListInstalled(cfg.PluginsDir) {
				in := pluginstore.InstalledInfo{Version: p.Version, Source: p.Source, Previous: p.Previous,
					Provides: p.Provides, Needs: storeNeeds(p.Needs)}
				if _, ok := pins[p.ID]; ok {
					in.Pinned = true
				}
				m[p.ID] = in
			}
			return m
		},
	})
	h.appsOps = apps.NewOps()
	h.apps = &apps.Service{
		DataDir:  cfg.DataDir,
		Ops:      h.appsOps,
		Node:     BuiltinAgentID,
		StageApp: pluginstore.StageApp,
		Audit: func(ctx context.Context, actor, event, target, detail string) {
			authn.Record(ctx, actor, event, target, detail)
		},
	}
	var pluginHelper *roothelper.Client
	if roothelper.Available("") {
		pluginHelper = roothelper.NewClient("")
		pluginHelper.Timeout = pluginstore.HelperTimeout
	}
	h.pluginInstaller = &pluginstore.Installer{
		Service:      h.pluginStore,
		DataDir:      cfg.DataDir,
		PluginsDir:   cfg.PluginsDir,
		Pins:         hubStorePins{h: h},
		HelperClient: pluginHelper,
		Reload:       h.ReloadPlugins,
		Health: func(id string) (string, string, bool) {
			for _, p := range h.HubPlugins().Plugins {
				if p.ID == id {
					return p.State, p.LastError, true
				}
			}
			return "", "", false
		},
		Audit: func(ctx context.Context, actor, event, target, detail string) {
			authn.Record(ctx, actor, event, target, detail)
		},
	}
	// The result of a restore mode that ran before this start (#651).
	h.recordRestoreResult(ctx)
	// A database switch made while the hub was stopped (#944).
	h.recordDatabaseMove(ctx)
	if err := h.loadRollout(ctx); err != nil {
		h.log.Warn("reading the state of the last update of the servers", "err", err)
	}
	h.automations = automation.NewStore(db, store.Read)
	h.initAutomationEngine()
	h.appTokens = apps.NewTokenStore(db, store.Read)
	h.appAPI = newAppAPIState()
	relay := NewNotificationRelay(h.notifier)
	h.relay = relay
	relay.OnDrop = h.recordRelayDrop
	h.appAPI.onNotify = func(ctx context.Context, n AppNotification) error {
		_, err := relay.Publish(ctx, RelayRequest{
			SourceType: "app",
			SourceID:   n.NodeID + "/" + n.AppID,
			Title:      n.Title,
			Body:       n.Body,
			Severity:   n.Severity,
		})
		return err
	}
	h.agents.notifyRelay = relay
	h.appTokens.OnChange(h.appAPI.purge)
	// Only the relay uses this handler, so it needs no rule for plain HTTP.
	appHandler := newAppAPIHandler(h.appTokens, h.appAPI, h.demoted.Load, nil)
	h.agents.appRelay = func(ctx context.Context, req *agentv1.AppRelayRequest) (*agentv1.AppRelayResponse, error) {
		return relayAppRequest(ctx, appHandler, req)
	}
	if err := h.initFailover(); err != nil {
		return fail(fmt.Errorf("failover: %w", err))
	}
	h.loadFence()
	h.seedClusterRegistry(ctx)
	return h, nil
}

// Rejection returns why an enrolled agent was last refused because of its
// version, if it has not connected since.
func (h *Hub) Rejection(id string) (Rejection, bool) {
	return h.agents.rejection(id)
}

// Updates returns the manager that looks for new releases.
func (h *Hub) Updates() *update.Manager { return h.updates }

// Agents returns a snapshot of the connected agents, ordered by id.
func (h *Hub) Agents() []AgentInfo {
	return h.agents.agents()
}

// Metrics returns the recent metrics reported by an agent, oldest first. known
// is false when the hub has never seen the agent.
func (h *Hub) Metrics(agentID string) (samples []MetricsSample, known bool) {
	return h.agents.metricsHistory(agentID)
}

// MetricsHistory returns the stored metrics history, for the API of ranges
// (#416). It is never nil in a hub made by New.
func (h *Hub) MetricsHistory() *metricsHistory { return h.history }

// SendCommand sends a command to a connected agent and waits for its result.
// It returns ErrAgentNotFound if the agent is not connected and
// ErrAgentDisconnected if it goes away before answering.
func (h *Hub) SendCommand(ctx context.Context, agentID string, cmd *agentv1.Command) (*agentv1.CommandResult, error) {
	return h.agents.sendCommand(ctx, agentID, cmd)
}

// AgentConn returns a client connection to the hub's agent service over the
// in-process transport. The built-in agent uses it. Close it when done.
func (h *Hub) AgentConn() (*grpc.ClientConn, error) {
	return h.transport.Dial()
}

// Close releases the hub resources. Only the first call does anything: a
// second one must not release the data directory or the database lock again,
// which by then may belong to the next hub.
func (h *Hub) Close() error {
	h.closeOnce.Do(func() {
		h.rollout.stop()
		h.apt.stop()
		h.updates.Close()
		h.seen.close() // records the connected agents a last time, before the database closes
		h.closeErr = h.store.Close()
		h.unlockDir()
	})
	return h.closeErr
}

// Serve serves HTTP on ln until ctx is cancelled, then shuts down gracefully.
// With tls_cert and tls_key set it serves HTTPS on ln instead (https.go).
func (h *Hub) Serve(ctx context.Context, ln net.Listener) error {
	exposed, err := h.exposeHTTP(ln)
	if err != nil {
		_ = ln.Close()
		return err
	}
	ln = exposed
	// The background work below stops with ctx. When the HTTP server fails by
	// itself nobody cancels the caller's context, so Serve must: otherwise it
	// would wait for that work forever instead of returning the error.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	srv := &http.Server{
		Handler:           NewHandler(Deps{UI: h.ui, Agents: h, Layouts: h, Preferences: h, QuickCommands: h, Log: h.log, Auth: h.auth, Fleet: h, Updates: h.updates, Rollout: h, Apt: h, Plugins: h, PluginsDir: h.cfg.PluginsDir, PluginCaller: h, PluginMediationDB: h.db, PluginGrantsDir: plugin.DefaultGrantsDir, PluginHelperSock: roothelper.DefaultSocketPath, PluginReload: h.ReloadPlugins, Store: h.pluginStore, StoreApps: h.pluginStore, StoreAppCatalog: h.pluginStore, StoreInstaller: h.pluginInstaller, Apps: h, AppsPolicy: h, AppsBind: h, AppTokenVerifier: h.appTokens, AppAPI: h.appAPI, Automations: h.automations, AutomationEngine: h.automationEngine, PureHub: h, Features: h, Disks: h, DiskLayers: h, DiskLifecycle: h, Smart: h, DiskUsage: h, Version: h.version, DatabaseProblem: h.dbState.get, Certificates: h, Stats: h.stats, MetricsToken: h.cfg.Prometheus.Token, Backup: h, Alerts: h.alertControl(), Channels: h.alertChannels(), ChannelTester: h.channelTester(), Terminal: h.Terminal(), Power: h, Units: h, OsRelease: h, DatabaseCheck: h, Inventory: h, Migration: h, Maintenance: h.InMaintenance, Demoted: h.demoted.Load, RedundancyPair: h.RegisterPromotionToken, OOB: h.oob, Promote: h.promote, Failover: h, FailoverDetector: h.failover, Fence: h.fencedBy, StoreAppScreenshots: h.pluginStore, Screenshots: pluginstore.NewScreenshotCache(nil), AppSettings: h.appSettings, AppsAutoUpdate: h.appsAutoUpdate, Doctor: h, NetSetup: h}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute, // bodies are small JSON; WebSockets leave the server after the upgrade
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}

	// The built-in agent talks to the agent service over the in-process
	// transport; remote agents use the network listener below.
	grpcSrv := grpc.NewServer(grpc.MaxRecvMsgSize(maxAgentMessageBytes))
	agentv1.RegisterAgentServiceServer(grpcSrv, h.agents)
	go func() { _ = grpcSrv.Serve(h.transport.Listener()) }()
	defer grpcSrv.Stop() // agent streams are long-lived, so a graceful stop would wait forever

	// A context cancelled while the hub is still starting (slower with
	// PostgreSQL, where startup queries take a network round trip) is a
	// request to stop, not a failure.
	if err := h.startAgentListener(ctx); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	defer h.stopAgentListener()
	defer h.term.closeAll(closeHubShutdown)

	if h.cfg.BuiltinAgent {
		stopAgent, err := h.startBuiltinAgent(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		defer stopAgent()
	}

	// The hub's plugins run beside its servers, each in its own process; they
	// are stopped (SIGTERM, then SIGKILL) before Serve returns.
	defer h.startPlugins(ctx)()

	h.discardStalePending()
	stopLocal, socketProblem := h.serveLocal(ln.Addr().String())
	defer stopLocal()
	h.updates.SetStatusSocket(socketProblem)
	dbDone := h.watchDatabase(ctx)
	certDone := h.watchCertificates(ctx)
	defer func() {
		cancel()
		<-dbDone
		<-certDone
	}()

	// The update checks and the automatic rollouts must run in one hub only;
	// a hub that loses the database lock to another one ends them (#344) and
	// starts them again when the lock is free (#356).
	h.timersMu.Lock()
	h.serveCtx = ctx
	h.timersMu.Unlock()
	if !h.demoted.Load() {
		h.startTimers()
	}
	defer h.endTimers()

	auditDone := make(chan struct{})
	go func() {
		defer close(auditDone)
		h.auth.Run(ctx)
	}()
	defer func() { <-auditDone }()

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	h.writeRunning(socketProblem)
	h.log.Info("hub listening", "addr", ln.Addr().String())

	restart := false
	select {
	case err := <-errc:
		cancel() // before the deferred waits for the background work
		return err
	case <-ctx.Done():
	case <-h.restartReq:
		// A restore from the dashboard was staged (#651): stop as for a
		// stop, and tell the caller to run the restore mode and start again.
		restart = true
		h.log.Warn("stopping to restore a backup")
		cancel()
	}

	h.log.Info("shutting down")
	shutdownCtx, stopShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer stopShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	if restart {
		return ErrRestart
	}
	return nil
}

// ErrRestart is what Serve returns when the hub stopped to restore a backup
// (#651): close the hub, run RestoreMode and start a new one (RunWithRestore).
var ErrRestart = errors.New("the hub stopped to restore a backup")

// serveAgents starts the listener for remote agents: gRPC over TLS 1.3 with
// the hub's own CA. Streams need the client certificate of an enrolled agent;
// only Enroll works without one. The returned function stops it.
func (h *Hub) serveAgents(addr string) (stop func(), err error) {
	tlsConfig, validUntil, err := h.fleet.CA().ServerTLSRenewing(time.Now, func(notAfter time.Time) {
		h.listenerCertEnd.Store(notAfter)
		h.log.Info("the certificate of the agent listener was renewed", "valid_until", notAfter.UTC().Format(time.RFC3339))
	})
	if err != nil {
		return nil, fmt.Errorf("agent listener certificate: %w", err)
	}
	h.listenerCertEnd.Store(validUntil)
	h.log.Info("agent listener certificate", "valid_until", validUntil.UTC().Format(time.RFC3339), "renewed_before_end", "30 days")
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("agent listener: %w", err)
	}
	srv := grpc.NewServer(h.agentServerOptions(tlsConfig)...)
	agentv1.RegisterAgentServiceServer(srv, h.agents)
	agentv1.RegisterEnrollmentServiceServer(srv, enrollServer{hub: h})
	agentv1.RegisterReplicationServiceServer(srv, replicationServer{hub: h})
	if h.agentServerTune != nil {
		h.agentServerTune(srv)
	}
	go func() { _ = srv.Serve(ln) }()
	h.agentAddr.Store(ln.Addr().String())
	h.log.Info("agent listener ready", "addr", ln.Addr().String(), "ca", h.fleet.CA().Fingerprint())
	return srv.Stop, nil
}

// AgentAddr is where the listener for remote agents is bound, or "" while it
// is off.
func (h *Hub) AgentAddr() string {
	addr, _ := h.agentAddr.Load().(string)
	return addr
}

// BuiltinAgentID is the id of the agent that runs inside the hub.
const BuiltinAgentID = "local"

// startBuiltinAgent runs the agent of the hub's own server. It talks to the
// hub through the same contract as any remote agent, over the in-process
// transport. The returned function stops it and waits for it to finish.
func (h *Hub) startBuiltinAgent(ctx context.Context) (stop func(), err error) {
	conn, err := h.AgentConn()
	if err != nil {
		return nil, fmt.Errorf("built-in agent: %w", err)
	}
	agentCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := agent.Run(agentCtx, conn, agent.Options{
			// The hub's own server reverts unconfirmed changes too (#1299).
			// StateDir stays unset: the rest of it is for remote agents.
			ManagerReverts: agent.NewManagerRevertRunner(filepath.Join(h.cfg.DataDir, "manager-reverts"), "", 0),
			Version:        h.version,
			ID:             BuiltinAgentID,
			Log:            h.log.With("component", "builtin-agent"),
			// `regulus node-access enable` on the hub's own machine leaves
			// its handoff file in the hub's data directory.
			SSHHandoffDir: h.cfg.DataDir,
			Apt:           h.aptOptions(),
			Power:         h.powerOptions(),
			OsRelease:     agent.OsReleaseOptions{Enabled: true, Home: h.cfg.DataDir},
			Inventory:     agent.InventoryOptions{Enabled: true},
			Smart:         h.smartOptions(),
			DiskUsage:     agent.DiskUsageOptions{Enabled: true},
			// Off unless the hub's own configuration turns it on (SEC-1).
			Protection: agent.ProtectionOptions{Enabled: h.cfg.Protection},
		})
		if err != nil {
			h.log.Error("built-in agent stopped", "err", err)
		}
	}()
	h.log.Info("built-in agent enabled")
	return func() {
		cancel()
		<-done
		_ = conn.Close()
	}, nil
}

// StaleAfter is how long an agent may stay silent before it is reported as
// stale.
func (h *Hub) StaleAfter() time.Duration {
	return h.agents.staleAfter()
}

// Subscribe returns a channel of the JSON events pushed on GET /api/stream and
// a function that ends the subscription.
func (h *Hub) Subscribe() (<-chan []byte, func()) {
	return h.agents.events.subscribe()
}

// Deps are what the HTTP handler serves.
type Deps struct {
	// UI holds the compiled dashboard.
	UI fs.FS
	// Agents, Layouts and Log may be nil in tests; the agent list is then empty
	// and the layout endpoints answer 404.
	Agents AgentSource
	// Disks serves the physical disks and their moves (inventory.read). May be
	// nil in tests; the endpoints then answer 404.
	Disks         DiskSource
	DiskLayers    DiskLayerSource
	DiskLifecycle DiskLifecycleSource
	Layouts       LayoutStore
	Preferences   PreferencesStore
	// QuickCommands keeps each user's terminal quick commands; nil answers 404.
	QuickCommands QuickCommandStore
	Log           *slog.Logger
	// Auth protects the API. A nil Auth leaves it open, which is only meant for
	// tests.
	Auth *auth.Service
	// Fleet enrolls and revokes remote agents. May be nil in tests; the
	// endpoints then answer 404.
	Fleet FleetControl
	// Updates reports and steers the updates of the hub. May be nil in tests;
	// the endpoints then answer 404.
	Updates UpdateControl
	// Rollout updates the managed servers to the version of the hub. May be nil
	// in tests; the endpoints then answer 404.
	Rollout RolloutControl
	// Apt refreshes and upgrades the packages of the servers (#451). May be nil: the endpoints then answer 404.
	Apt AptControl
	// Power restarts and shuts down a server from its node window (#705). May
	// be nil: the endpoints then answer 404.
	Power PowerControl
	// Units repairs the units an agent reported as missing (units.go); nil
	// answers 404.
	Units UnitsControl
	// OsRelease runs the read-only check for a newer release of the
	// distribution on a node (osrelease.go); nil answers 404.
	OsRelease OsReleaseControl
	// Inventory serves the inventory of the servers (#62, inventory.system).
	// May be nil: the endpoints then answer 404.
	Inventory InventoryControl
	// RedundancyPair registers a candidate hub's promotion token (#1073).
	RedundancyPair func(ctx context.Context, by, agentID, token, keyFingerprint string) error
	// OOB serves /api/account/oob/link (#1151).
	OOB *OOBManager
	// Promote serves /api/redundancy/promote* and /api/redundancy/demote (#105).
	Promote *PromoteManager
	// Failover serves GET /api/failover/status, POST /api/failover/override,
	// and POST /api/failover/unstable/clear (#1088).
	Failover         FailoverControl
	FailoverDetector *FailoverDetector
	// PlannedSwitch serves GET/POST /api/failover/planned-switch and
	// POST /api/failover/planned-switch/confirm-wipe (#1094).
	PlannedSwitch     *PlannedSwitchCoordinator
	PlannedSwitchWipe func(ctx context.Context, actor string) error
	// Plugins reports the hub's own plugins. May be nil: GET /api/plugins then
	// shows the hub's plugins as off.
	Plugins PluginSource
	// PluginsDir is the plugins directory the dashboard's plugin pages are read
	// from (GET /api/plugins/ui, the pages and the bridge). Empty: none.
	PluginsDir        string
	PluginCaller      PluginCaller
	PluginMediationDB *sql.DB
	PluginGrantsDir   string
	PluginHelperSock  string
	PluginReload      func()
	// PureHub enforces pure-hub workload and plugin restrictions (#1076).
	PureHub PureHubPolicy
	// Store reads the plugin store's sources (GET /api/store). May be nil: the
	// page then shows no source and no plugin.
	Store StoreSource
	// StoreApps downloads the package of an app of the store (POST
	// /api/store/apps/{id}/install and update). May be nil: those routes then
	// answer that apps are not available.
	StoreApps StoreAppSource
	// StoreAppCatalog provides catalog versions and update confirmation
	// defaults for installed store apps (#845, #805).
	StoreAppCatalog StoreAppCatalog
	// StoreInstaller installs, updates and removes plugins from the store.
	// May be nil: those routes then answer that plugins are off.
	StoreInstaller StoreInstaller
	// StoreAppScreenshots and Screenshots serve hub-verified app screenshots (#906).
	StoreAppScreenshots StoreAppScreenshots
	Screenshots         *pluginstore.ScreenshotCache
	// Apps serves the Apps page (internal/apps): Docker, custom apps and the
	// lifecycle on the hub's machine. May be nil: those routes then answer
	// that apps are not available.
	Apps AppsNodes
	// AppSettings serves GET/PUT /api/apps/{id}/settings (#897). No hub sets
	// it yet: while nil the routes answer that the settings are not available.
	AppSettings AppSettingsStore
	// AppsAutoUpdate serves GET/PUT /api/apps/auto-update (#587).
	AppsAutoUpdate *AppsAutoUpdateManager
	// Automations serves /api/automations (#1167, #1168).
	Automations      AutomationStore
	AutomationEngine *automation.Engine
	// AppsPolicy persists per-app update confirmation settings (#845).
	AppsPolicy AppsPolicyStore
	// AppsBind serves GET/PUT /api/settings/apps-bind (#988).
	AppsBind AppsBindControl
	// AppTokenVerifier and AppAPI serve /api/app/v1/* (#1103).
	AppTokenVerifier AppTokenVerifier
	AppAPI           *appAPIState
	// AppsSource reads a public GitHub repository for an automated app
	// (POST /api/apps/automated/analyze). May be nil: the real GitHub is used.
	AppsSource AppsAnalyzer
	// AppsImages resolves an image typed in the automated app builder to a
	// digest (POST /api/apps/automated/image, #1183). May be nil: the real
	// registries are read.
	AppsImages AppsImageResolver
	// Features serves GET/PUT /api/settings/features (#1138).
	Features    FeaturesControl
	FeatureBusy featureBusyChecker
	// Version is the version the hub was built with. The enrollment answer
	// carries it when it is a release, so a new agent installs the same one.
	Version string
	// DatabaseProblem returns why the database is not answering, or "" when it
	// is. Nil means "no problem", as for SQLite and in tests. Only whether
	// there is a problem is ever sent to a client, never the text.
	DatabaseProblem func() string
	// Certificates reports when the hub's certificates end. May be nil in
	// tests; the endpoint then answers 404.
	Certificates CertificateSource
	// MetricsToken, when not empty, turns on GET /metrics for this bearer
	// token (#389). Empty: the endpoint does not exist.
	MetricsToken string
	// Stats holds the counters of GET /metrics. May be nil.
	Stats *Stats
	// Alerts serves the alerts and their rules (#415). May be nil: the
	// endpoints then answer 404.
	Alerts AlertControl
	// Channels and ChannelTester serve the delivery channels of the alerts
	// (#650). May be nil: the routes then answer 404 alert_channels_unavailable.
	Channels      AlertChannels
	ChannelTester ChannelTester
	// Backup makes the backup downloaded from the dashboard (#418). May be nil:
	// the endpoint then answers 404.
	Backup BackupControl
	// Smart serves the disks' health (smart.go). May be nil: the routes then
	// answer 404.
	Smart     SmartSource
	DiskUsage DiskUsageSource
	// Migration moves the database to the other backend (#124). May be nil:
	// the routes then answer 404 migration_unavailable.
	Migration MigrationControl
	// Maintenance reports whether the hub refuses changes because it moves
	// its database. Nil means never.
	Maintenance func() bool
	// Demoted reports whether another hub holds the PostgreSQL active-hub
	// lock (#1043, NODE-2): this hub is read-only and refuses changes.
	Demoted func() bool
	// Fence returns what fenced this hub (fence.go), nil while it is not.
	// Nil means never.
	Fence func() *fenceTarget
	// Terminal serves the SSH state of a node and the terminal (terminal.go).
	// May be nil: the routes then answer 404 terminal_unavailable.
	Terminal TerminalControl
	// DatabaseCheck runs the checks of `regulus db check` for POST
	// /api/database/check (#884). May be nil: the endpoint then answers 404.
	DatabaseCheck DatabaseCheck
	// Doctor runs self-diagnosis checks for GET /api/doctor (#1347).
	Doctor DoctorRunner
	// NetSetup serves the guided network setup wizard (#1345).
	NetSetup NetSetupControl
}

// route is a protected API endpoint.
type route struct {
	pattern string
	handler http.Handler
	// needsAuth marks the account endpoints, which only exist when the hub
	// has an auth service.
	needsAuth bool
}

// apiRoutes lists the endpoints under /api/ that need a login, other than the
// ones of the auth package. They must all be described in openapi.yaml.
func apiRoutes(d Deps) []route {
	h := layoutHandlers{layouts: d.Layouts, log: d.Log}
	pr := preferencesHandlers{prefs: d.Preferences, log: d.Log}
	qc := quickCommandHandlers{store: d.QuickCommands, log: d.Log}
	f := fleetHandlers{fleet: d.Fleet, version: d.Version}
	l := listenerHandlers{fleet: d.Fleet}
	u := updateHandlers{updates: d.Updates}
	r := rolloutHandlers{rollout: d.Rollout}
	ap := aptHandlers{apt: d.Apt}
	al := alertHandlers{alerts: d.Alerts, auth: d.Auth}
	ch := &channelHandlers{channels: d.Channels, tester: d.ChannelTester, auth: d.Auth, log: d.Log}
	bk := &backupHandlers{backup: d.Backup, auth: d.Auth, log: d.Log}
	pm := &pluginMediation{
		db:         d.PluginMediationDB,
		auth:       d.Auth,
		pluginsDir: d.PluginsDir,
		grantsDir:  d.PluginGrantsDir,
		helperSock: d.PluginHelperSock,
		reload:     d.PluginReload,
	}
	pui := pluginUI{dir: d.PluginsDir, disks: d.Disks, diskLayers: d.DiskLayers, smart: d.Smart, smartAudit: smartAudit(d.Auth), caller: d.PluginCaller, mediator: pm, auth: d.Auth}
	dl := diskLifecycleRoutes{src: d.DiskLifecycle, audit: d.Auth}
	term := terminalRoutes{t: d.Terminal}
	pw := powerRoutes{p: d.Power}
	un := unitsRoutes{u: d.Units}
	osr := osReleaseRoutes{c: d.OsRelease}
	dbc := dbCheckHandlers{check: d.DatabaseCheck}
	inv := inventoryRoutes{c: d.Inventory}
	sm := smartRoutes{src: d.Smart, audit: smartAudit(d.Auth)}
	du := diskUsageRoutes{src: d.DiskUsage, audit: diskUsageAudit(d.Auth)}
	mg := migrationHandlers{m: d.Migration}
	// Without authentication (tests that exercise the handlers alone) there is
	// no user to check.
	need := func(permission string, next http.Handler) http.Handler {
		if d.Auth == nil {
			return next
		}
		return auth.RequirePermission(permission, next)
	}
	needAny := func(permissions []string, next http.Handler) http.Handler {
		if d.Auth == nil {
			return next
		}
		return auth.RequireAnyPermission(permissions, next)
	}
	policy := d.AppsPolicy
	if policy == nil {
		if p, ok := d.Apps.(AppsPolicyStore); ok {
			policy = p
		}
	}
	cat := d.StoreAppCatalog
	if cat == nil {
		if c, ok := d.Store.(StoreAppCatalog); ok {
			cat = c
		}
	}
	var auditApps func(context.Context, string, string, string, string)
	if d.Auth != nil {
		auditApps = d.Auth.Record
	}
	// stepUp marks the actions that need a recent proof of the password
	// (auth.RequireStepUp, #279): they give a lasting way in (the agent
	// listener, an enrollment token), take a server away (revoke), or install
	// software as root (updates). Listed in docs/authentication.md.
	stepUp := func(next http.Handler) http.Handler {
		if d.Auth == nil {
			return next
		}
		return d.Auth.RequireStepUp(next)
	}
	feat := featuresAPI{ctrl: d.Features, busy: d.FeatureBusy}
	ab := appsBindAPI{ctrl: d.AppsBind}
	au := automationsAPI{store: d.Automations, engine: d.AutomationEngine, stepUp: stepUp, audit: auditApps}
	fo := failoverAPI{ctrl: d.Failover}
	ps := plannedSwitchAPI{coord: d.PlannedSwitch, confirmWipe: d.PlannedSwitchWipe}
	routes := []route{
		{pattern: "GET /api/agents", handler: need(auth.PermServersRead, agentsHandler(d.Agents))},
		{pattern: "GET /api/agents/{id}", handler: need(auth.PermServersRead, agentGetHandler(d.Agents))},
		{pattern: "GET /api/agents/{id}/metrics", handler: need(auth.PermServersRead, metricsHandler(d.Agents))},
		{pattern: "GET /api/agents/{id}/disks", handler: need(auth.PermInventoryRead, agentDisksHandler(d.Disks))},
		{pattern: "GET /api/agents/{id}/disk-layers", handler: need(auth.PermInventoryRead, agentDiskLayersHandler(d.DiskLayers))},
		{pattern: "GET /api/agents/{id}/ssh", handler: need(auth.PermServersRead, sshHandler(d.Terminal))},
		{pattern: "POST /api/agents/{id}/terminal/ticket", handler: term.audited(need(auth.PermTerminalOpen, term.stepUpUnlessLive(stepUp, auth.RequireJSON(http.HandlerFunc(term.ticket))))), needsAuth: true},
		{pattern: "GET /api/agents/{id}/terminal", handler: need(auth.PermTerminalOpen, auth.RefuseTokens(http.HandlerFunc(term.serve))), needsAuth: true},
		{pattern: "GET /api/agents/{id}/power", handler: need(auth.PermServersRead, http.HandlerFunc(pw.status))},
		{pattern: "POST /api/agents/{id}/restart", handler: pw.audited(need(auth.PermServersPower, stepUp(auth.RequireJSON(pw.do(PowerRestart))))), needsAuth: true},
		{pattern: "POST /api/agents/{id}/shutdown", handler: pw.audited(need(auth.PermServersPower, stepUp(auth.RequireJSON(pw.do(PowerShutdown))))), needsAuth: true},
		{pattern: "POST /api/agents/{id}/wake", handler: pw.audited(need(auth.PermServersPower, stepUp(auth.RequireJSON(pw.wake())))), needsAuth: true},
		{pattern: "POST /api/agents/{id}/units/repair", handler: need(auth.PermCoreUpdate, stepUp(auth.RequireJSON(http.HandlerFunc(un.repair)))), needsAuth: true},
		{pattern: "POST /api/agents/{id}/os-release/check", handler: need(auth.PermCoreUpdate, auth.RequireJSON(http.HandlerFunc(osr.check))), needsAuth: true},
		{pattern: "GET /api/agents/{id}/inventory", handler: need(auth.PermInventorySystem, http.HandlerFunc(inv.get))},
		{pattern: "POST /api/agents/{id}/inventory/refresh", handler: need(auth.PermInventorySystem, auth.RequireJSON(http.HandlerFunc(inv.refresh)))},
		{pattern: "GET /api/disks", handler: need(auth.PermInventoryRead, http.HandlerFunc(dl.list))},
		{pattern: "GET /api/disks/{key}/events", handler: need(auth.PermInventoryRead, http.HandlerFunc(dl.events))},
		{pattern: "PATCH /api/disks/{key}", handler: need(auth.PermInventoryManage, auth.RequireJSON(http.HandlerFunc(dl.update)))},
		{pattern: "GET /api/disks/moves", handler: need(auth.PermInventoryRead, diskMovesHandler(d.Disks))},
		{pattern: "GET /api/agents/{id}/smart", handler: need(auth.PermInventoryRead, http.HandlerFunc(sm.agent))},
		{pattern: "GET /api/disks/smart/history", handler: need(auth.PermInventoryRead, http.HandlerFunc(sm.history))},
		{pattern: "GET /api/agents/{id}/disk-usage", handler: need(auth.PermInventoryRead, http.HandlerFunc(du.agent))},
		{pattern: "GET /api/disks/io/history", handler: need(auth.PermInventoryRead, http.HandlerFunc(du.history))},
		{pattern: "GET /api/disks/usage/ranking", handler: need(auth.PermInventoryRead, http.HandlerFunc(du.ranking))},
		{pattern: "GET /api/layout", handler: http.HandlerFunc(h.get)},
		{pattern: "PUT /api/layout", handler: need(auth.PermLayoutEdit, auth.RequireJSON(http.HandlerFunc(h.put)))},
		{pattern: "GET /api/me/quick-commands", handler: need(auth.PermTerminalOpen, http.HandlerFunc(qc.get))},
		{pattern: "PUT /api/me/quick-commands", handler: need(auth.PermTerminalOpen, auth.RequireJSON(http.HandlerFunc(qc.put)))},
		{pattern: "GET /api/store", handler: needAny([]string{auth.PermPluginsManage, auth.PermAppsManage, auth.PermAutomationsManage}, storeHandler(d.Store, d.StoreInstaller))},
		{pattern: "GET /api/store/progress", handler: need(auth.PermPluginsManage, storeProgressHandler(d.StoreInstaller))},
		{pattern: "POST /api/store/plugins/{id}/install", handler: need(auth.PermPluginsManage, stepUp(auth.RequireJSON(withPureHubPluginCheck(d.PureHub, d.Store, storeInstallHandler(d.StoreInstaller)))))},
		{pattern: "POST /api/store/plugins/{id}/update", handler: need(auth.PermPluginsManage, stepUp(auth.RequireJSON(storeUpdateHandler(d.StoreInstaller))))},
		{pattern: "GET /api/store/plugins/{id}/diagnosis", handler: need(auth.PermPluginsManage, storeDiagnosisHandler(d.StoreInstaller))},
		{pattern: "POST /api/store/plugins/{id}/repair", handler: need(auth.PermPluginsManage, stepUp(auth.RequireJSON(storeRepairHandler(d.StoreInstaller))))},
		{pattern: "POST /api/store/plugins/{id}/rollback", handler: need(auth.PermPluginsManage, stepUp(auth.RequireJSON(storeRollbackHandler(d.StoreInstaller))))},
		{pattern: "POST /api/store/plugins/{id}/pin", handler: need(auth.PermPluginsManage, auth.RequireJSON(storePinHandler(d.StoreInstaller)))},
		{pattern: "DELETE /api/store/plugins/{id}/pin", handler: need(auth.PermPluginsManage, auth.RequireJSON(storeUnpinHandler(d.StoreInstaller)))},
		{pattern: "DELETE /api/store/plugins/{id}", handler: need(auth.PermPluginsManage, stepUp(auth.RequireJSON(storeRemoveHandler(d.StoreInstaller))))},
		{pattern: "GET /api/store/apps/{id}", handler: need(auth.PermAppsManage, storeAppDetailHandler(d.Store))},
		{pattern: "GET /api/store/apps/{id}/screenshots/{index}", handler: need(auth.PermAppsManage, storeAppScreenshotHandler(d.StoreAppScreenshots, d.Screenshots))},
		{pattern: "POST /api/store/apps/{id}/install", handler: need(auth.PermAppsManage, stepUp(auth.RequireJSON(withPureHubAppCheck(d.PureHub, storeAppInstallHandler(d.StoreApps, d.Apps)))))},
		{pattern: "POST /api/store/apps/{id}/update", handler: need(auth.PermAppsManage, stepUp(auth.RequireJSON(storeAppUpdateHandler(d.StoreApps, d.Apps, policy, cat))))},
		{pattern: "POST /api/store/automations/{id}/install", handler: need(auth.PermAutomationsManage, stepUp(auth.RequireJSON(storeAutomationInstallHandler(d.Store, d.Automations, auditApps))))},
		{pattern: "GET /api/apps", handler: need(auth.PermAppsManage, appsHandler(d.Apps, policy, cat))},
		{pattern: "GET /api/apps/auto-update", handler: need(auth.PermAppsManage, appsAutoUpdateGetHandler(d.AppsAutoUpdate))},
		{pattern: "PUT /api/apps/auto-update", handler: need(auth.PermAppsManage, stepUp(auth.RequireJSON(appsAutoUpdatePutHandler(d.AppsAutoUpdate))))},
		{pattern: "GET /api/apps/runtimes", handler: need(auth.PermAppsManage, appsRuntimesHandler(d.Apps))},
		{pattern: "POST /api/apps/refresh", handler: need(auth.PermAppsManage, auth.RequireJSON(appsRefreshHandler(d.Apps, policy, cat)))},
		{pattern: "POST /api/apps/runtime/install", handler: need(auth.PermAppsManage, stepUp(auth.RequireJSON(withPureHubAppCheck(d.PureHub, appsRuntimeInstallHandler(d.Apps)))))},
		{pattern: "POST /api/apps/automated/analyze", handler: need(auth.PermAppsManage, auth.RequireJSON(appsAnalyzeHandler(d.AppsSource)))},
		{pattern: "POST /api/apps/automated/image", handler: need(auth.PermAppsManage, auth.RequireJSON(appsImageHandler(d.AppsImages)))},
		{pattern: "POST /api/apps/automated/render", handler: need(auth.PermAppsManage, auth.RequireJSON(appsRenderHandler(d.Apps)))},
		{pattern: "POST /api/apps/custom/check", handler: need(auth.PermAppsManage, auth.RequireJSON(appsCheckHandler(d.Apps)))},
		{pattern: "POST /api/apps/custom", handler: need(auth.PermAppsManage, stepUp(auth.RequireJSON(withPureHubAppCheck(d.PureHub, appsCustomInstallWithBind(d.Apps, d.AppsBind)))))},
		{pattern: "POST /api/apps/{id}/start", handler: need(auth.PermAppsManage, auth.RequireJSON(withPureHubAppCheck(d.PureHub, appsControlHandler(d.Apps, apps.OpStart))))},
		{pattern: "POST /api/apps/{id}/stop", handler: need(auth.PermAppsManage, auth.RequireJSON(appsControlHandler(d.Apps, apps.OpStop)))},
		{pattern: "POST /api/apps/{id}/restart", handler: need(auth.PermAppsManage, auth.RequireJSON(withPureHubAppCheck(d.PureHub, appsControlHandler(d.Apps, apps.OpRestart))))},
		{pattern: "POST /api/apps/{id}/rollback", handler: need(auth.PermAppsManage, stepUp(auth.RequireJSON(withPureHubAppCheck(d.PureHub, appsControlHandler(d.Apps, apps.OpRollback)))))},
		{pattern: "PUT /api/apps/{id}/update-policy", handler: need(auth.PermAppsManage, auth.RequireJSON(appsUpdatePolicyHandler(d.Apps, policy, cat, auditApps)))},
		{pattern: "GET /api/apps/{id}/settings", handler: need(auth.PermAppsManage, appsSettingsGetHandler(d.AppSettings))},
		{pattern: "PUT /api/apps/{id}/settings", handler: need(auth.PermAppsManage, stepUp(auth.RequireJSON(appsSettingsPutHandler(d.AppSettings))))},
		{pattern: "DELETE /api/apps/{id}", handler: need(auth.PermAppsManage, stepUp(auth.RequireJSON(appsRemoveHandler(d.Apps, policy))))},
		{pattern: "GET /api/plugins", handler: need(auth.PermPluginsManage, pluginsHandler(d.Plugins))},
		{pattern: "POST /api/hub/pure-hub", handler: need(auth.PermCoreConfigure, stepUp(auth.RequireJSON(pureHubSwitchHandler(d.PureHub))))},
		{pattern: "POST /api/plugins/{id}/pure-hub-approval", handler: need(auth.PermPluginsManage, stepUp(auth.RequireJSON(pureHubPluginApprovalHandler(d.PureHub))))},
		{pattern: "GET /api/plugins/ui", handler: http.HandlerFunc(pui.list)},
		{pattern: "GET /api/plugins/{id}/ui", handler: http.HandlerFunc(pui.page)},
		{pattern: "GET /api/plugins/{id}/module", handler: http.HandlerFunc(pui.module)},
		{pattern: "POST /api/plugins/{id}/call", handler: auth.RequireJSON(http.HandlerFunc(pui.call))},
		{pattern: "GET /api/plugins/{id}/mediation", handler: need(auth.PermPluginsManage, http.HandlerFunc(pm.mediationHandler))},
		{pattern: "POST /api/plugins/{id}/effects/{effectId}/undo", handler: need(auth.PermPluginsManage, stepUp(auth.RequireJSON(http.HandlerFunc(pm.undoEffectHandler))))},
		{pattern: "GET /api/plugins/{id}/grants", handler: need(auth.PermPluginsManage, http.HandlerFunc(pm.grantsGetHandler))},
		{pattern: "POST /api/plugins/{id}/grants/approve", handler: need(auth.PermPluginsManage, stepUp(auth.RequireJSON(http.HandlerFunc(pm.grantsApproveHandler))))},
		{pattern: "GET /api/stream", handler: need(auth.PermServersRead, auth.RefuseTokens(streamHandler(d.Agents, stillAllowed(d.Auth, auth.PermServersRead), d.Stats)))},
		{pattern: "GET /api/agents/listener", handler: need(auth.PermServersRead, http.HandlerFunc(l.get)), needsAuth: true},
		{pattern: "PUT /api/agents/listener", handler: need(auth.PermServersManage, stepUp(auth.RequireJSON(http.HandlerFunc(l.put)))), needsAuth: true},
		{pattern: "DELETE /api/agents/listener", handler: need(auth.PermServersManage, stepUp(auth.RequireJSON(http.HandlerFunc(l.del)))), needsAuth: true},
		{pattern: "GET /api/enrollment-tokens", handler: need(auth.PermServersManage, http.HandlerFunc(f.listTokens)), needsAuth: true},
		{pattern: "DELETE /api/enrollment-tokens/{id}", handler: need(auth.PermServersManage, auth.RequireJSON(http.HandlerFunc(f.revokeToken))), needsAuth: true},
		{pattern: "POST /api/enrollment-tokens", handler: need(auth.PermServersManage, stepUp(auth.RequireJSON(http.HandlerFunc(f.createToken)))), needsAuth: true},
		{pattern: "PATCH /api/agents/{id}", handler: need(auth.PermServersManage, auth.RequireJSON(http.HandlerFunc(f.rename))), needsAuth: true},
		{pattern: "PUT /api/agents/{id}/node-type", handler: need(auth.PermServersManage, auth.RequireJSON(agentNodeTypeHandler(d.Agents, d.Auth))), needsAuth: true},
		{pattern: "DELETE /api/agents/{id}", handler: need(auth.PermServersManage, stepUp(auth.RequireJSON(http.HandlerFunc(f.revoke)))), needsAuth: true},
		{pattern: "POST /api/agents/{id}/forget", handler: need(auth.PermServersForget, stepUp(auth.RequireJSON(http.HandlerFunc(f.forget)))), needsAuth: true},
		{pattern: "POST /api/redundancy/pair", handler: need(auth.PermServersManage, stepUp(auth.RequireJSON(redundancyPairHandler(d.RedundancyPair)))), needsAuth: true},
		{pattern: "GET /api/account/preferences", handler: http.HandlerFunc(pr.get), needsAuth: true},
		{pattern: "PUT /api/account/preferences", handler: auth.RequireJSON(http.HandlerFunc(pr.put)), needsAuth: true},
		{pattern: "GET /api/account/oob/link", handler: oobLinkStatusHandler(d.OOB), needsAuth: true},
		{pattern: "POST /api/account/oob/link", handler: stepUp(auth.RequireJSON(oobLinkStartHandler(d.OOB))), needsAuth: true},
		{pattern: "DELETE /api/account/oob/link", handler: stepUp(auth.RequireJSON(oobUnlinkHandler(d.OOB))), needsAuth: true},
		{pattern: "GET /api/redundancy/promote", handler: needAny([]string{auth.PermServersRead, auth.PermHubPromote}, promoteStatusHandler(d.Promote)), needsAuth: true},
		{pattern: "POST /api/redundancy/promote/approve", handler: need(auth.PermHubPromote, stepUp(auth.RequireJSON(promoteApproveHandler(d.Promote)))), needsAuth: true},
		{pattern: "POST /api/redundancy/promote/cancel", handler: need(auth.PermHubPromote, auth.RequireJSON(promoteCancelHandler(d.Promote))), needsAuth: true},
		{pattern: "POST /api/redundancy/demote", handler: need(auth.PermHubPromote, stepUp(auth.RequireJSON(promoteDemoteHandler(d.Promote)))), needsAuth: true},
		{pattern: "GET /api/updates", handler: need(auth.PermCoreUpdate, http.HandlerFunc(u.status)), needsAuth: true},
		{pattern: "PUT /api/updates/settings", handler: need(auth.PermCoreUpdate, stepUp(auth.RequireJSON(http.HandlerFunc(u.settings)))), needsAuth: true},
		{pattern: "POST /api/updates/check", handler: need(auth.PermCoreUpdate, auth.RequireJSON(http.HandlerFunc(u.check))), needsAuth: true},
		{pattern: "POST /api/updates/download", handler: need(auth.PermCoreUpdate, auth.RequireJSON(http.HandlerFunc(u.download))), needsAuth: true},
		{pattern: "GET /api/updates/rollout", handler: need(auth.PermCoreUpdate, http.HandlerFunc(r.status)), needsAuth: true},
		{pattern: "POST /api/updates/rollout", handler: need(auth.PermCoreUpdate, stepUp(auth.RequireJSON(http.HandlerFunc(r.start)))), needsAuth: true},
		{pattern: "POST /api/updates/rollout/stop", handler: need(auth.PermCoreUpdate, auth.RequireJSON(http.HandlerFunc(r.stop))), needsAuth: true},
		{pattern: "POST /api/updates/host/repair", handler: need(auth.PermCoreUpdate, stepUp(auth.RequireJSON(http.HandlerFunc(u.hostRepair)))), needsAuth: true},
		{pattern: "POST /api/updates/apply", handler: need(auth.PermCoreUpdate, stepUp(auth.RequireJSON(http.HandlerFunc(u.apply)))), needsAuth: true},
		{pattern: "GET /api/updates/apt", handler: need(auth.PermCoreUpdate, http.HandlerFunc(ap.status)), needsAuth: true},
		{pattern: "POST /api/updates/apt/refresh", handler: need(auth.PermCoreUpdate, auth.RequireJSON(http.HandlerFunc(ap.refresh))), needsAuth: true},
		{pattern: "POST /api/updates/apt/apply", handler: need(auth.PermCoreUpdate, stepUp(auth.RequireJSON(http.HandlerFunc(ap.apply)))), needsAuth: true},
		{pattern: "POST /api/updates/apt/stop", handler: need(auth.PermCoreUpdate, auth.RequireJSON(http.HandlerFunc(ap.stop))), needsAuth: true},
		{pattern: "POST /api/backup", handler: need(auth.PermBackupCreate, stepUp(auth.RequireJSON(http.HandlerFunc(bk.create)))), needsAuth: true},
		{pattern: "GET /api/backup/schedule", handler: need(auth.PermBackupCreate, http.HandlerFunc(bk.schedule)), needsAuth: true},
		{pattern: "PUT /api/backup/schedule", handler: need(auth.PermBackupCreate, stepUp(auth.RequireJSON(http.HandlerFunc(bk.setSchedule)))), needsAuth: true},
		{pattern: "POST /api/backup/run", handler: need(auth.PermBackupCreate, stepUp(auth.RequireJSON(http.HandlerFunc(bk.run)))), needsAuth: true},
		{pattern: "GET /api/backups/{name}", handler: need(auth.PermBackupCreate, stepUp(http.HandlerFunc(bk.download))), needsAuth: true},
		{pattern: "POST /api/backups/restore", handler: need(auth.PermBackupRestore, stepUp(http.HandlerFunc(bk.restoreUpload))), needsAuth: true},
		{pattern: "POST /api/backups/{name}/restore", handler: need(auth.PermBackupRestore, stepUp(auth.RequireJSON(http.HandlerFunc(bk.restore)))), needsAuth: true},
		{pattern: "GET /api/database/migration", handler: need(auth.PermStorageMigrate, http.HandlerFunc(mg.status)), needsAuth: true},
		{pattern: "POST /api/database/migration/check", handler: need(auth.PermStorageMigrate, auth.RequireJSON(http.HandlerFunc(mg.check))), needsAuth: true},
		{pattern: "POST /api/database/migration", handler: need(auth.PermStorageMigrate, stepUp(auth.RequireJSON(http.HandlerFunc(mg.start)))), needsAuth: true},
		{pattern: "POST /api/database/migration/cancel", handler: need(auth.PermStorageMigrate, auth.RequireJSON(http.HandlerFunc(mg.cancel))), needsAuth: true},
		{pattern: "POST /api/database/migration/switch", handler: need(auth.PermStorageMigrate, stepUp(auth.RequireJSON(http.HandlerFunc(mg.prepare)))), needsAuth: true},
		{pattern: "GET /api/alerts", handler: need(auth.PermAlertsRead, http.HandlerFunc(al.list)), needsAuth: true},
		{pattern: "GET /api/alerts/channels", handler: need(auth.PermAlertsManage, http.HandlerFunc(ch.list)), needsAuth: true},
		{pattern: "POST /api/alerts/channels", handler: need(auth.PermAlertsManage, stepUp(auth.RequireJSON(http.HandlerFunc(ch.create)))), needsAuth: true},
		{pattern: "PATCH /api/alerts/channels/{id}", handler: need(auth.PermAlertsManage, stepUp(auth.RequireJSON(http.HandlerFunc(ch.change)))), needsAuth: true},
		{pattern: "DELETE /api/alerts/channels/{id}", handler: need(auth.PermAlertsManage, stepUp(auth.RequireJSON(http.HandlerFunc(ch.remove)))), needsAuth: true},
		{pattern: "POST /api/alerts/channels/{id}/test", handler: need(auth.PermAlertsManage, stepUp(auth.RequireJSON(http.HandlerFunc(ch.test)))), needsAuth: true},
		{pattern: "GET /api/alerts/rules", handler: need(auth.PermAlertsRead, http.HandlerFunc(al.rules)), needsAuth: true},
		{pattern: "PATCH /api/alerts/rules/{condition}", handler: need(auth.PermAlertsManage, auth.RequireJSON(http.HandlerFunc(al.setRule))), needsAuth: true},
		{pattern: "POST /api/alerts/{id}/dismiss", handler: need(auth.PermAlertsRead, auth.RequireJSON(http.HandlerFunc(al.dismiss))), needsAuth: true},
		{pattern: "POST /api/alerts/{id}/acknowledge", handler: need(auth.PermAlertsAcknowledge, auth.RequireJSON(http.HandlerFunc(al.acknowledge))), needsAuth: true},
		{pattern: "POST /api/database/check", handler: need(auth.PermSettingsView, auth.RequireJSON(http.HandlerFunc(dbc.run))), needsAuth: true},
		{pattern: "GET /api/settings/features", handler: http.HandlerFunc(feat.get), needsAuth: true},
		{pattern: "PUT /api/settings/features", handler: need(auth.PermCoreConfigure, stepUp(auth.RequireJSON(http.HandlerFunc(feat.put)))), needsAuth: true},
		{pattern: "GET /api/settings/apps-bind", handler: needAny([]string{auth.PermSettingsView, auth.PermAppsManage}, http.HandlerFunc(ab.get)), needsAuth: true},
		{pattern: "PUT /api/settings/apps-bind", handler: need(auth.PermAppsManage, stepUp(auth.RequireJSON(http.HandlerFunc(ab.put)))), needsAuth: true},
		{pattern: "GET /api/certificates", handler: need(auth.PermServersManage, certificatesHandler(d.Certificates)), needsAuth: true},
		{pattern: "GET /api/redundancy/readiness", handler: need(auth.PermSettingsView, redundancyReadinessHandler(d.Agents))},
		{pattern: "GET /api/automations", handler: need(auth.PermAutomationsRead, http.HandlerFunc(au.list))},
		{pattern: "POST /api/automations", handler: need(auth.PermAutomationsManage, auth.RefuseTokens(auth.RequireJSON(http.HandlerFunc(au.create))))},
		{pattern: "GET /api/automations/{id}", handler: need(auth.PermAutomationsRead, http.HandlerFunc(au.get))},
		{pattern: "PUT /api/automations/{id}", handler: need(auth.PermAutomationsManage, auth.RefuseTokens(auth.RequireJSON(http.HandlerFunc(au.update))))},
		{pattern: "DELETE /api/automations/{id}", handler: need(auth.PermAutomationsManage, auth.RefuseTokens(auth.RequireJSON(http.HandlerFunc(au.del))))},
		{pattern: "POST /api/automations/{id}/enable", handler: need(auth.PermAutomationsManage, stepUp(auth.RequireJSON(http.HandlerFunc(au.enable)))), needsAuth: true},
		{pattern: "POST /api/automations/{id}/disable", handler: need(auth.PermAutomationsManage, auth.RefuseTokens(auth.RequireJSON(http.HandlerFunc(au.disable)))), needsAuth: true},
		{pattern: "POST /api/automations/{id}/dry-run", handler: need(auth.PermAutomationsRead, http.HandlerFunc(au.dryRun))},
		{pattern: "GET /api/automations/{id}/runs", handler: need(auth.PermAutomationsRead, http.HandlerFunc(au.runs))},
		{pattern: "GET /api/failover/status", handler: need(auth.PermSettingsView, http.HandlerFunc(fo.status))},
		{pattern: "POST /api/failover/override", handler: need(auth.PermServersManage, stepUp(auth.RequireJSON(http.HandlerFunc(fo.override))))},
		{pattern: "POST /api/failover/unstable/clear", handler: need(auth.PermServersManage, stepUp(auth.RequireJSON(http.HandlerFunc(fo.clearUnstable))))},
		{pattern: "GET /api/failover/planned-switch", handler: need(auth.PermSettingsView, http.HandlerFunc(ps.status))},
		{pattern: "POST /api/failover/planned-switch", handler: need(auth.PermServersManage, stepUp(auth.RequireJSON(http.HandlerFunc(ps.start))))},
		{pattern: "POST /api/failover/planned-switch/confirm-wipe", handler: need(auth.PermServersManage, stepUp(auth.RequireJSON(http.HandlerFunc(ps.wipe))))},
		{pattern: "GET /api/doctor", handler: need(auth.PermSettingsView, http.HandlerFunc(doctorHandlers{runner: d.Doctor}.get))},
		{pattern: "GET /api/setup/network", handler: need(auth.PermSettingsView, http.HandlerFunc(netSetupHandlers{ctrl: d.NetSetup, auth: d.Auth}.get))},
		{pattern: "POST /api/setup/network/validate", handler: need(auth.PermCoreConfigure, auth.RefuseTokens(auth.RequireJSON(http.HandlerFunc(netSetupHandlers{ctrl: d.NetSetup, auth: d.Auth}.validate)))), needsAuth: true},
		{pattern: "POST /api/apps/import-compose", handler: need(auth.PermAppsManage, auth.RequireJSON(http.HandlerFunc(appImportComposeHandler))), needsAuth: true},
		{pattern: "GET /api/openapi.yaml", handler: http.HandlerFunc(serveOpenAPI)},
	}
	for _, r := range auth.APIRoutes(d.Auth) {
		routes = append(routes, route{pattern: r.Pattern, handler: r.Handler, needsAuth: true})
	}
	return routes
}

// NewHandler returns the hub HTTP handler. The API (under /api/) requires a
// login, except for the endpoints of the auth package. The dashboard files,
// /healthz and /api/database (one boolean) are public: they hold no data, and
// the page asks for a login before it shows anything.
func NewHandler(d Deps) http.Handler {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	ui := d.UI
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintln(w, "ok")
	})
	// /api/database is public on purpose. While the database is down the hub
	// cannot check a session, so nobody could be told through an endpoint that
	// needs a login. It carries one boolean and nothing else: the reason, the
	// address and the user stay in the log, regulus status and the console.
	// "maintenance" is added only while the hub moves its database (#124), so
	// the page can say why changes are refused.
	mux.HandleFunc("GET /api/database", func(w http.ResponseWriter, _ *http.Request) {
		ok := d.DatabaseProblem == nil || d.DatabaseProblem() == ""
		body := map[string]bool{"ok": ok}
		if d.Maintenance != nil && d.Maintenance() {
			body["maintenance"] = true
		}
		if d.Demoted != nil && d.Demoted() {
			body["demoted"] = true
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(body)
	})

	// /metrics is not under /api/ and not behind a login: a scraper cannot
	// sign in, so it has its own bearer token (see prometheus.go). Without a
	// token there is no such endpoint.
	if d.MetricsToken != "" {
		mux.Handle("GET /metrics", metricsEndpointHandler(promSource{
			token: d.MetricsToken, version: d.Version, agents: d.Agents, certificates: d.Certificates,
			updates: d.Updates, rollout: d.Rollout, dbProblem: d.DatabaseProblem, stats: d.Stats,
			failover: d.FailoverDetector,
		}))
	}

	api := http.NewServeMux()
	for _, r := range apiRoutes(d) {
		if r.needsAuth && d.Auth == nil {
			continue
		}
		api.Handle(r.pattern, r.handler)
	}
	var protected http.Handler = api
	if d.Auth != nil {
		d.Auth.Register(mux)
		protected = d.Auth.Require(api)
	}
	if d.AppTokenVerifier != nil && d.AppAPI != nil {
		var secure func(*http.Request) bool
		if a := d.Auth; a != nil {
			secure = func(r *http.Request) bool { return a.IsHTTPS(r) || a.FromLoopback(r) }
		}
		mux.Handle("/api/app/v1/", newAppAPIHandler(d.AppTokenVerifier, d.AppAPI, d.Demoted, secure))
	}
	mux.Handle("/api/", protected)

	files := staticHandler(ui)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if _, err := fs.Stat(ui, "index.html"); err != nil {
			http.Error(w, "dashboard not built: run `make dashboard` before `make build`", http.StatusServiceUnavailable)
			return
		}
		files.ServeHTTP(w, r)
	})
	return withSecurityHeaders(fenceGuard(d.Fence, demotedGuard(d.Demoted, maintenanceGuard(d.Maintenance, mux))))
}

// stillAllowed makes the check an open stream repeats (see streamHandler); nil
// when the hub has no logins.
func stillAllowed(a *auth.Service, permission string) func(*http.Request) func(context.Context) bool {
	if a == nil {
		return nil
	}
	return func(r *http.Request) func(context.Context) bool { return a.SessionCheck(r, permission) }
}
