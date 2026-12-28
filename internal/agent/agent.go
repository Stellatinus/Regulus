package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/CodexCircle/Regulus/internal/apt"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/inventory"
	"github.com/CodexCircle/Regulus/internal/managers"
	"github.com/CodexCircle/Regulus/internal/noderole"
	"github.com/CodexCircle/Regulus/internal/pki"
	"github.com/CodexCircle/Regulus/internal/power"
	"github.com/CodexCircle/Regulus/internal/protocol"
	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/update"
)

const (
	// Used when the hub does not say how often to report.
	defaultHeartbeatInterval = 15 * time.Second
	defaultMetricsInterval   = 10 * time.Second

	// The smallest interval a hub may ask for.
	minInterval = 10 * time.Millisecond

	collectTimeout = 5 * time.Second
)

// Options configure Run.
type Options struct {
	// Version is the agent release version sent in Hello.
	Version string
	// ID is the agent id. Leave it empty to let the hub assign one; the
	// assigned id is reused when the agent reconnects.
	ID string
	// Collector gathers metrics. Defaults to the Linux collector (CPU, memory,
	// disks, network, uptime), or to one that reports only the time and the
	// uptime where /proc is not available.
	Collector Collector
	// Log defaults to slog.Default().
	Log *slog.Logger
	// UpdateDir is the agent's data directory when this agent may update itself:
	// the downloaded release and the request for the installer go there. Empty
	// (the built-in agent, or an agent without the installer unit) refuses the
	// ApplyUpdate command.
	UpdateDir string
	// Verifier checks the signature of an update before the installer is asked;
	// the installer checks it again as root.
	Verifier update.Verifier
	// MinBackoff and MaxBackoff bound the wait between reconnection attempts
	// (defaults 1s and 30s).
	MinBackoff, MaxBackoff time.Duration
	// Connected, when set, is called each time the hub has accepted the agent
	// on a new session (after its welcome). The agent uses it to make a renewed
	// certificate the one on disk once it has worked (Credentials.Confirm). It
	// must not block.
	Connected func()
	// SSHHandoffDir is the directory where `regulus node-access enable` leaves
	// ssh-handoff.json for this agent: the agent's data directory, or the hub's
	// for the built-in agent. Empty: no handoff is looked for.
	SSHHandoffDir string
	// SSHAuthorizedKeys is the file whose presence says SSH access is on
	// (default /etc/regulus/ssh/authorized_keys); tests change it.
	SSHAuthorizedKeys string
	// SSHDState reads the state of the node's sshd ("missing", "stopped",
	// "running" or ""); nil reads the real machine. Tests set it.
	SSHDState func() string
	// SSHDialAddr is where the node's sshd listens (default 127.0.0.1 and the
	// Port of its configuration, 22 without one); tests change it.
	SSHDialAddr string
	// SSHDialTimeout bounds the connection to sshd (default 30 s).
	SSHDialTimeout time.Duration
	// Apt turns on the state of the operating system's packages (#451): read
	// without privileges, sent with the heartbeats when it changed, and the
	// commands AptRefresh and AptUpgrade handed to the root helper. The zero
	// value reports nothing, which the hub shows as "this server does not
	// report its packages".
	Apt AptOptions
	// Power turns on the restart and shutdown of the machine from the hub
	// (#705), through the root helper. The zero value reports the commands as
	// disabled.
	Power PowerOptions
	// Apps turns on the apps of this node (apps.go). The zero value reports
	// nothing and refuses AppRequest.
	Apps AppsOptions
	// Units turns on the check of the agent's own Regulus units, sent with the
	// heartbeats, and the repair the hub can ask for (units.go). The zero value
	// reports nothing, which the hub shows as "not reported".
	Units UnitsOptions
	// OsRelease turns on the read-only check for a newer release of the
	// distribution (osrelease.go, #911). The zero value reports nothing and
	// refuses OsReleaseCheck.
	OsRelease OsReleaseOptions
	// AcceptPromotionAutonomously reports the node's local opt-in to
	// autonomous promotion (#105, SEC-2, NODE-3).
	AcceptPromotionAutonomously bool
	// ReplayRing is how many reports the agent keeps to send again after the
	// hub was away (replay.go, #334): 0 is DefaultReplayRing, a negative
	// number keeps none.
	ReplayRing int
	// StateDir is the agent's data directory, where the replay window the last
	// hub offered is kept (replay.go, #934), so that an agent restarted while
	// its hub is away still collects reports to send again. Empty (the
	// built-in agent, which is never apart from its hub) keeps nothing.
	StateDir string
	// Inventory turns on the inventory of the machine (inventory.go, #62).
	// The zero value sends none and refuses InventoryRefresh.
	Inventory InventoryOptions
	// Smart turns on the reading of the disks' S.M.A.R.T. health through its
	// root helper (smart.go, #149). The zero value sends no SmartReport.
	Smart SmartOptions
	// DiskUsage turns on per-disk kernel I/O counters, per-service cgroup v2
	// I/O accounting, and approximate service directory space (diskusage.go, #151).
	DiskUsage DiskUsageOptions
	// PinnedCAFingerprint is the SHA-256 fingerprint of the cluster root CA,
	// used to verify signed hub announcements and delegation revocations.
	PinnedCAFingerprint string
	// ManagerReverts drives commit-confirmed reverts on the agent and persists
	// pending reverts across restarts (#1299). When nil and StateDir is set, a
	// default runner backed by StateDir/manager-reverts is created.
	ManagerReverts      *ManagerRevertRunner
	ManagerRevertSocket string
	// Protection turns on detection of the five protection managers (#762).
	Protection ProtectionOptions
}

// RejectedError is returned by Run when the hub refuses the agent for good:
// it is revoked or unknown. Retrying would not help, so Run does not. A
// refusal because of versions is different: updating the hub or the agent
// fixes it, so Run keeps trying (see versionRejection).
type RejectedError struct {
	Reason  agentv1.Reject_Reason
	Message string
}

func (e *RejectedError) Error() string {
	return fmt.Sprintf("rejected by the hub (%s): %s", e.Reason, e.Message)
}

// versionRejection reports whether a refusal is about versions, which change
// when something is updated.
func versionRejection(r agentv1.Reject_Reason) bool {
	return r == agentv1.Reject_REASON_UNSUPPORTED_PROTOCOL_VERSION || r == agentv1.Reject_REASON_AGENT_TOO_OLD
}

type agent struct {
	opts   Options
	log    *slog.Logger
	client agentv1.AgentServiceClient
	system *agentv1.SystemInfo
	id     string
	// updating is set while an update is being fetched.
	updating atomic.Bool
	// collecting is set while a metrics collection runs; stuckLogged keeps the
	// log to one line per episode.
	collecting  atomic.Bool
	stuckLogged atomic.Bool
	// tunnels counts the open SSH tunnels (ssh.go); handoffErrLogged keeps an
	// unreadable handoff file to one log line.
	tunnels          atomic.Int32
	handoffErrLogged atomic.Bool
	// The last reading of the node's sshd state and when it was taken (ssh.go).
	sshdMu   sync.Mutex
	sshdLast string
	sshdAt   time.Time

	// The state of the packages (apt.go): the last one read, the one the hub
	// was told (this session's loop only), a signal that the state changed so
	// the loop sends it now, and whether a command is running.
	aptMu       sync.Mutex
	aptCur      *agentv1.AptState
	aptReported *agentv1.AptState
	// The security facts read with the state of the packages (#1115), and
	// those the hub has on this connection.
	factsCur      *agentv1.SecurityFacts
	factsReported *agentv1.SecurityFacts
	aptChanged    chan struct{}
	aptBusy       atomic.Bool
	// powerBusy is set from a power command until the machine goes down (power.go).
	powerBusy atomic.Bool
	// apps is the state of the node's apps and the single-run guard (apps.go).
	apps appsState
	// units is the last reading of the agent's own units (units.go).
	units      unitsState
	protection protectionState
	// aptResend makes the next heartbeat carry the state even when it did not
	// change: a command ended, and the hub waits for the answer.
	aptResend atomic.Bool
	// aptProg is what the root helper says it is doing during an apt operation
	// (#871): the last progress read, and the one the hub was told (this
	// session's loop only).
	aptProg         *agentv1.AptProgress
	aptProgReported *agentv1.AptProgress

	// The replay of reports after an outage (replay.go): the ring, the window
	// the last hub offered (nanoseconds, 0 for none), whether a session is
	// up, and the metrics interval the hub last asked for (nanoseconds).
	replay       replayRing
	replayWindow atomic.Int64
	// keptWindow is the window in StateDir (the session loop only).
	keptWindow   time.Duration
	online       atomic.Bool
	metricsEvery atomic.Int64
	// offline wakes collectOffline when a session ends.
	offline chan struct{}
	// inv is the inventory's state (inventory.go).
	inv inventoryState

	// The disks' health (smart.go): the last report read, and a signal that a
	// new one is there for the session loop to send.
	smartMu      sync.Mutex
	smartCur     *agentv1.SmartReport
	smartChanged chan struct{}

	// Disk usage and per-service I/O (diskusage.go, #151).
	diskUsageMu      sync.Mutex
	diskUsageCur     *agentv1.DiskUsageReport
	diskUsageChanged chan struct{}

	managerReverts *ManagerRevertRunner
}

// stableAfter is how long a connection must have lasted for the next retry to
// start again from the shortest delay.
var stableAfter = 30 * time.Second

// reconnectJitter spreads the retries of many agents: a wait is a random
// time between half of the delay and all of it, so that agents that lost the
// hub together (it restarted) do not come back together.
var reconnectJitter = func(d time.Duration) time.Duration {
	if d <= 1 {
		return d
	}
	return d/2 + rand.N(d/2+1)
}

// Run connects to the hub over conn and serves it until ctx is cancelled, in
// which case it returns nil. Connection failures are retried with exponential
// backoff; a rejection by the hub is returned as a *RejectedError.
func Run(ctx context.Context, conn grpc.ClientConnInterface, opts Options) error {
	if opts.Collector == nil {
		opts.Collector = defaultCollector()
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	if opts.MinBackoff <= 0 {
		opts.MinBackoff = time.Second
	}
	if opts.MaxBackoff < opts.MinBackoff {
		opts.MaxBackoff = max(30*time.Second, opts.MinBackoff)
	}

	a := &agent{
		opts:   opts,
		log:    opts.Log,
		client: agentv1.NewAgentServiceClient(conn),
		system: systemInfo(),
		id:     opts.ID,

		aptChanged:       make(chan struct{}, 1),
		smartChanged:     make(chan struct{}, 1),
		diskUsageChanged: make(chan struct{}, 1),
		offline:          make(chan struct{}, 1),
		managerReverts:   opts.ManagerReverts,
	}
	if a.managerReverts == nil && opts.StateDir != "" {
		a.managerReverts = NewManagerRevertRunner(filepath.Join(opts.StateDir, "manager-reverts"), opts.ManagerRevertSocket, 0)
	}
	bgCtx, bgCancel := context.WithCancel(ctx)
	var bgWG sync.WaitGroup
	defer func() {
		bgCancel()
		bgWG.Wait()
	}()
	if a.managerReverts != nil {
		bgWG.Add(1)
		go func() {
			defer bgWG.Done()
			if err := a.managerReverts.Recover(bgCtx); err != nil {
				a.log.Error("manager commit-confirmed revert recovery failed", "err", err)
			}
		}()
	}
	a.replay.max = opts.ReplayRing
	if a.replay.max == 0 {
		a.replay.max = DefaultReplayRing
	}
	if a.replay.max > 0 {
		// What the last hub offered, before the first session: the agent may
		// start while that hub is away (#934).
		if w := loadReplayWindow(opts.StateDir); w > 0 {
			a.replayWindow.Store(int64(w))
			a.keptWindow = w
		}
		bgWG.Add(1)
		go func() {
			defer bgWG.Done()
			a.collectOffline(bgCtx)
		}()
	}
	if opts.Apt.Enabled {
		bgWG.Add(1)
		go func() {
			defer bgWG.Done()
			a.watchApt(bgCtx)
		}()
	}
	if opts.Smart.on() {
		bgWG.Add(1)
		go func() {
			defer bgWG.Done()
			a.watchSmart(bgCtx)
		}()
	}
	if opts.DiskUsage.on() {
		bgWG.Add(1)
		go func() {
			defer bgWG.Done()
			a.watchDiskUsage(bgCtx)
		}()
	}

	backoff := opts.MinBackoff
	for {
		started := time.Now()
		established, err := a.session(ctx)
		lived := time.Since(started)
		if ctx.Err() != nil {
			return nil
		}
		var rejected *RejectedError
		identityInUse := status.Code(err) == codes.AlreadyExists
		if identityInUse {
			// The hub closed this stream because a newer connection with the same
			// identity took over: two machines hold one certificate (a cloned
			// disk or virtual machine). Reconnecting at once would only throw the
			// other one out in turn, forever, so wait the longest time.
			backoff = opts.MaxBackoff
			a.log.Warn("the hub has another connection with this agent's identity (a cloned machine?); waiting before trying again", "err", err, "retry_in", backoff)
		} else if errors.As(err, &rejected) {
			if !versionRejection(rejected.Reason) {
				return err
			}
			// Stay up and ask again slowly: the hub or this agent will be
			// updated, and nobody should have to restart the service.
			backoff = opts.MaxBackoff
			a.log.Error("the hub refuses this agent because of the versions involved; it will keep trying", "err", err, "retry_in", backoff)
		} else if pki.IsHubMismatch(err) {
			// The endpoint answered TLS, but with a different CA than the one
			// this agent is pinned to: wrong hub or tampering. Never accept it,
			// log a distinct error so the console shows "mismatch", and wait
			// the longest backoff so the logs do not flood while an operator
			// changes the hub address or resets the node (#974).
			backoff = opts.MaxBackoff
			a.log.Error("hub CA mismatch: the endpoint answered with a different CA than the pinned hub; refusing to connect", "err", err, "retry_in", backoff)
		} else {
			a.log.Warn("connection to the hub lost", "err", err, "retry_in", backoff)
		}
		// Start over from the shortest delay only after a connection that held:
		// one that the hub accepted and dropped at once is no better than one it
		// refused, and retrying it every second would be a loop.
		if established && lived >= stableAfter && !identityInUse {
			backoff = opts.MinBackoff
		}
		select {
		case <-time.After(reconnectJitter(backoff)):
		case <-ctx.Done():
			return nil
		}
		backoff = min(backoff*2, opts.MaxBackoff)
	}
}

// session runs one connection to the hub. established tells whether the hub
// accepted the agent before the session ended.
func (a *agent) session(ctx context.Context) (established bool, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	stream, err := a.client.Connect(ctx)
	if err != nil {
		return false, err
	}
	// What the hub has been told of the helper's result: Hello's, then each
	// heartbeat that carried a different one (#411).
	reported := a.lastUpdateResult()
	// A new connection tells the hub the state of the packages again.
	a.aptReported = nil
	a.factsReported = nil
	a.aptProgReported = nil
	a.apps.mu.Lock()
	a.apps.reported = ""
	a.apps.mu.Unlock()
	a.resetUnitsReported()
	a.resetProtectionReported()
	a.resetInventory()
	if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Hello{Hello: &agentv1.Hello{
		ProtocolVersion:           protocol.Version,
		MinProtocolVersion:        protocol.MinSupported,
		AgentVersion:              a.opts.Version,
		AgentId:                   a.id,
		System:                    a.system,
		UpdateResult:              reported,
		SupportsClusterState:      true,
		SupportsConfirmedBackends: true,
		SupportsAppRollback:       true,
		SupportsAppInstance:       true,
		FailoverCapable:           true,
		SupportsWakeOnLan:         true,
	}}}); err != nil && !errors.Is(err, io.EOF) {
		return false, err
	} // on EOF the stream was closed by the hub: Recv below returns the reason

	first, err := stream.Recv()
	if err != nil {
		// The network listener refuses an agent that is unknown or revoked
		// before Hello is answered. Retrying cannot help.
		if c := status.Code(err); c == codes.PermissionDenied || c == codes.Unauthenticated {
			return false, &RejectedError{Reason: agentv1.Reject_REASON_UNAUTHORIZED, Message: status.Convert(err).Message()}
		}
		return false, err
	}
	var welcome *agentv1.Welcome
	switch p := first.GetPayload().(type) {
	case *agentv1.HubMessage_Welcome:
		welcome = p.Welcome
	case *agentv1.HubMessage_Reject:
		return false, &RejectedError{Reason: p.Reject.GetReason(), Message: p.Reject.GetMessage()}
	default:
		return false, errors.New("the hub did not answer Hello with Welcome or Reject")
	}
	// The hub must pick a version this agent speaks; anything else is a hub
	// that does not follow the contract, and nothing it sends can be trusted
	// to mean what this agent thinks.
	if v := welcome.GetProtocolVersion(); v < protocol.MinSupported || v > protocol.Version {
		return false, fmt.Errorf("the hub chose protocol version %d, but this agent speaks %d to %d", v, protocol.MinSupported, protocol.Version)
	}
	if welcome.GetAgentId() != "" {
		a.id = welcome.GetAgentId()
	}
	updateOnly := welcome.GetUpdateOnly()
	if !updateOnly {
		if len(welcome.GetRevocations()) > 0 {
			a.applyRevocations(welcome.GetRevocations())
		}
		if ann := welcome.GetAnnouncement(); ann != nil {
			a.applySignedAnnouncement(ann)
		}
		if welcome.GetRole() != "" {
			if err := a.applyClusterState(welcome.GetRole(), welcome.GetPureHub(), welcome.GetTerm(), welcome.GetHubs()); err != nil {
				a.log.Warn("refused cluster state in Welcome", "err", err)
			}
		}
	}
	if updateOnly {
		a.log.Warn("connected to the hub only to be updated: this agent is too old for it", "agent", a.id, "protocol_version", welcome.GetProtocolVersion(), "notice", welcome.GetNotice())
	} else {
		a.log.Info("connected to the hub", "agent", a.id, "protocol_version", welcome.GetProtocolVersion())
		if len(welcome.GetConfirmedBackends()) > 0 {
			a.applyConfirmedBackends(ctx, welcome.GetConfirmedBackends())
		}
	}
	a.markConnected()
	if a.opts.Connected != nil {
		a.opts.Connected()
	}

	heartbeat := time.NewTicker(intervalOr(welcome.GetHeartbeatInterval().AsDuration(), defaultHeartbeatInterval))
	defer heartbeat.Stop()
	metricsEvery := intervalOr(welcome.GetMetricsInterval().AsDuration(), defaultMetricsInterval)
	metrics := time.NewTicker(metricsEvery)
	defer metrics.Stop()

	// The reports kept while the hub was away go first, oldest first, beside
	// the live ones (replay.go). A hub that offers no window gets none.
	a.metricsEvery.Store(int64(metricsEvery))
	window := welcome.GetReplayWindow().AsDuration()
	if updateOnly || a.replay.max <= 0 || window <= 0 {
		window = 0
		a.replay.clear()
	}
	a.replayWindow.Store(int64(window))
	if !updateOnly && a.replay.max > 0 && window != a.keptWindow {
		// An update-only session says nothing about what the hub offers.
		if err := saveReplayWindow(a.opts.StateDir, window); err != nil {
			a.log.Warn("the replay window could not be kept; an agent restarted while the hub is away will not collect reports until it meets the hub again", "err", err)
		} else {
			a.keptWindow = window
		}
	}
	a.online.Store(true)
	defer func() {
		a.online.Store(false)
		select {
		case a.offline <- struct{}{}:
		default:
		}
	}()
	var backlog []*agentv1.MetricsReport
	if window > 0 {
		backlog = a.replay.take(window, time.Now())
	}
	defer func() { a.replay.putBack(backlog, time.Now()) }()
	var replayTick <-chan time.Time
	if len(backlog) > 0 {
		a.log.Info("sending the reports kept while the hub was away", "reports", len(backlog))
		t := time.NewTicker(replayGap)
		defer t.Stop()
		replayTick = t.C
	}

	msgs := make(chan *agentv1.HubMessage)
	recvErr := make(chan error, 1)
	go func() {
		for {
			msg, err := stream.Recv()
			if err != nil {
				recvErr <- err
				return
			}
			select {
			case msgs <- msg:
			case <-ctx.Done():
				return
			}
		}
	}()

	// Results of commands that take a while and run beside the loop.
	results := make(chan *agentv1.CommandResult, 4)
	appsResults := make(chan *agentv1.CommandResult, 4)

	// When the hub has already ended the stream, a send fails with a bare EOF
	// and the reason (a revocation, a newer connection with this identity) is
	// what Recv reports; give the receiving goroutine a moment to deliver it.
	sendErr := func(err error) error {
		if errors.Is(err, io.EOF) {
			select {
			case rerr := <-recvErr:
				return rerr
			case <-time.After(time.Second):
			}
		}
		return err
	}

	// Collected reports come back here; see startCollection.
	reports := make(chan *agentv1.MetricsReport, 1)
	// Inventory snapshots come back here (inventory.go); the ticker compares
	// the fingerprint. Without the inventory both stay silent.
	invOut := make(chan inventoryOut, 1)
	var invCheck <-chan time.Time
	inventoryOn := a.opts.Inventory.Enabled && !updateOnly

	// handoffSent is the public key of the handoff this connection has sent.
	handoffSent := ""
	// The outcomes of commit-confirmed changes that this session sends.
	reverts := &reportSender{
		runner: a.managerReverts,
		acked:  welcome.GetSupportsManagerRevertAck(),
		send: func(ev *agentv1.ManagerRevertEvent) error {
			return stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_ManagerRevert{ManagerRevert: ev}})
		},
	}
	if a.managerReverts != nil {
		reverts.settle = a.managerReverts.settle
	}

	// Report right away so the hub has data without waiting for a full interval.
	if err := a.sendHeartbeat(stream, &reported); err != nil {
		return true, sendErr(err)
	}
	// A session that exists only to be updated carries no metrics: the hub
	// ignores them, and an agent that cannot keep up with the hub's format
	// should not spend the machine on collecting them.
	if updateOnly {
		metrics.Stop()
	} else {
		a.startCollection(ctx, reports)
		// Every new connection tells the hub the last disk health read.
		if err := a.sendSmart(stream); err != nil {
			return true, sendErr(err)
		}
		if err := a.sendDiskUsage(stream); err != nil {
			return true, sendErr(err)
		}
		// A key the node left for the hub goes along with every new connection
		// until the hub confirms it.
		if err := a.sendHandoff(stream, &handoffSent); err != nil {
			return true, sendErr(err)
		}
		// What waits for the hub, also from before a restart (#1312).
		if err := reverts.flush(); err != nil {
			return true, sendErr(err)
		}
	}
	if inventoryOn {
		a.startInventoryCheck(ctx, true, invOut)
		t := time.NewTicker(durOr(a.opts.Inventory.CheckEvery, 5*time.Minute))
		defer t.Stop()
		invCheck = t.C
	}

	// Only this goroutine sends on the stream, which gRPC requires.
	for {
		select {
		case <-heartbeat.C:
			if err := a.sendHeartbeat(stream, &reported); err != nil {
				return true, sendErr(err)
			}
			// The node's command may have left the file since the last tick.
			if !updateOnly {
				if err := a.sendHandoff(stream, &handoffSent); err != nil {
					return true, sendErr(err)
				}
			}
		case <-metrics.C:
			a.startCollection(ctx, reports)
		case <-a.aptChanged:
			if err := a.sendHeartbeat(stream, &reported); err != nil {
				return true, sendErr(err)
			}
		case <-invCheck:
			a.startInventoryCheck(ctx, false, invOut)
		case inv := <-invOut:
			if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Inventory{Inventory: inv.snap}}); err != nil {
				return true, sendErr(err)
			}
			ids, again := a.inventorySent(inv.snap)
			for _, id := range ids {
				if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_CommandResult{CommandResult: &agentv1.CommandResult{CommandId: id, Success: true}}}); err != nil {
					return true, sendErr(err)
				}
			}
			if again {
				a.startInventory(ctx, inventory.TriggerRequest, "", invOut)
			}
		case <-a.smartChanged:
			if !updateOnly {
				if err := a.sendSmart(stream); err != nil {
					return true, sendErr(err)
				}
			}
		case <-a.diskUsageChanged:
			if !updateOnly {
				if err := a.sendDiskUsage(stream); err != nil {
					return true, sendErr(err)
				}
			}
		case report := <-reports:
			if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Metrics{Metrics: report}}); err != nil {
				return true, sendErr(err)
			}
			if window > 0 {
				a.replay.push(report, true, time.Now())
			}
		case <-replayTick:
			r := backlog[0]
			backlog = backlog[1:]
			r.Replayed = true
			if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Metrics{Metrics: r}}); err != nil {
				return true, sendErr(err)
			}
			if len(backlog) == 0 {
				replayTick = nil
			}
		case <-a.revertWake():
			if !updateOnly {
				if err := reverts.flush(); err != nil {
					return true, sendErr(err)
				}
			}
		case <-reverts.due:
			reverts.settled()
		case msg := <-msgs:
			if ack := msg.GetManagerRevertAck(); ack != nil {
				reverts.ack(ack.GetSeq())
			}
			if rev := msg.GetRevocation(); rev != nil {
				a.applyRevocations([]*agentv1.SignedDelegationRevocation{rev})
			}
			if ann := msg.GetAnnouncement(); ann != nil {
				a.applySignedAnnouncement(ann)
			}
			cmd := msg.GetCommand()
			if cmd == nil {
				continue
			}
			if au, ok := cmd.GetKind().(*agentv1.Command_ApplyUpdate); ok {
				// Fetching takes a while; heartbeats go on meanwhile.
				a.startUpdate(ctx, cmd.GetId(), au.ApplyUpdate, results)
				continue
			}
			if ot, ok := cmd.GetKind().(*agentv1.Command_OpenTunnel); ok && !updateOnly {
				// Dialing sshd and the relay itself take a while.
				a.startTunnel(ctx, cmd.GetId(), ot.OpenTunnel, results)
				continue
			}
			switch k := cmd.GetKind().(type) {
			case *agentv1.Command_AptRefresh:
				a.startApt(ctx, cmd.GetId(), apt.OpUpdate, nil, results)
				continue
			case *agentv1.Command_AppRequest:
				a.startApps(ctx, cmd.GetId(), k.AppRequest, results, appsResults)
				continue
			case *agentv1.Command_InventoryRefresh:
				if inventoryOn {
					a.startInventory(ctx, inventory.TriggerRequest, cmd.GetId(), invOut)
					continue
				}
			case *agentv1.Command_OsReleaseCheck:
				if a.opts.OsRelease.Enabled {
					a.startOsRelease(ctx, cmd.GetId(), results)
					continue
				}
			case *agentv1.Command_PowerRestart:
				a.startPower(ctx, cmd.GetId(), power.OpReboot, results)
				continue
			case *agentv1.Command_PowerShutdown:
				a.startPower(ctx, cmd.GetId(), power.OpPoweroff, results)
				continue
			case *agentv1.Command_HostRepair:
				// Writing one small file: answered here, not in the background.
				if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_CommandResult{CommandResult: a.hostRepair(ctx, cmd.GetId(), k.HostRepair)}}); err != nil {
					return true, sendErr(err)
				}
				continue
			case *agentv1.Command_UpdateClusterState:
				if !updateOnly {
					res := &agentv1.CommandResult{CommandId: cmd.GetId(), Success: true}
					if err := a.applyClusterState(k.UpdateClusterState.GetRole(), k.UpdateClusterState.GetPureHub(), k.UpdateClusterState.GetTerm(), k.UpdateClusterState.GetHubs()); err != nil {
						res.Success = false
						res.Error = err.Error()
					}
					if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_CommandResult{CommandResult: res}}); err != nil {
						return true, sendErr(err)
					}
					continue
				}
			case *agentv1.Command_WakeOnLan:
				if !updateOnly {
					res := &agentv1.CommandResult{CommandId: cmd.GetId(), Success: true}
					if err := wakeOnLan(k.WakeOnLan); err != nil {
						res.Success = false
						res.Error = err.Error()
					}
					if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_CommandResult{CommandResult: res}}); err != nil {
						return true, sendErr(err)
					}
					continue
				}
			case *agentv1.Command_ConfirmManagerBackend:
				if !updateOnly {
					res := &agentv1.CommandResult{CommandId: cmd.GetId(), Success: true}
					if err := a.applyConfirmedBackend(ctx, k.ConfirmManagerBackend.GetManager(), k.ConfirmManagerBackend.GetBackend()); err != nil {
						res.Success = false
						res.Error = err.Error()
					}
					if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_CommandResult{CommandResult: res}}); err != nil {
						return true, sendErr(err)
					}
					continue
				}
			case *agentv1.Command_AptUpgrade:
				op := apt.OpUpgrade
				switch {
				case len(k.AptUpgrade.GetPackages()) > 0:
					// Only the chosen packages (#711); the helper checks every name.
					op = apt.OpUpgradeSelected
				case k.AptUpgrade.GetSecurityOnly():
					op = apt.OpUpgradeSecurity
				}
				a.startApt(ctx, cmd.GetId(), op, k.AptUpgrade.GetPackages(), results)
				continue
			}
			res := a.runCommand(cmd, heartbeat, metrics)
			if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_CommandResult{CommandResult: res}}); err != nil {
				return true, sendErr(err)
			}
		case res := <-appsResults:
			if err := a.sendHeartbeat(stream, &reported); err != nil {
				return true, sendErr(err)
			}
			if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_CommandResult{CommandResult: res}}); err != nil {
				return true, sendErr(err)
			}
		case res := <-results:
			if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_CommandResult{CommandResult: res}}); err != nil {
				return true, sendErr(err)
			}
		case err := <-recvErr:
			return true, err
		case <-ctx.Done():
			return true, ctx.Err()
		}
	}
}

// startUpdate runs the update in the background and delivers its result.
func (a *agent) startUpdate(ctx context.Context, id string, au *agentv1.ApplyUpdate, results chan<- *agentv1.CommandResult) {
	if !a.updating.CompareAndSwap(false, true) {
		select {
		case results <- &agentv1.CommandResult{CommandId: id, Error: "an update is already being fetched"}:
		default:
		}
		return
	}
	go func() {
		defer a.updating.Store(false)
		res := a.applyUpdate(ctx, id, au)
		select {
		case results <- res:
		case <-ctx.Done():
		}
	}()
}

// sendHeartbeat sends a heartbeat. When the update helper's result differs
// from the one the hub already has (*reported), it goes along (#411): a helper
// that refuses a request changes nothing and does not restart the agent, so no
// Hello would tell the hub.
func (a *agent) sendHeartbeat(stream agentv1.AgentService_ConnectClient, reported **agentv1.UpdateResult) error {
	hb := &agentv1.Heartbeat{
		SentAt:                      timestamppb.Now(),
		SshAccess:                   a.sshAccess(),
		Power:                       a.powerState(),
		OsRelease:                   a.osReleaseState(),
		AcceptPromotionAutonomously: a.opts.AcceptPromotionAutonomously,
	}
	cur := a.lastUpdateResult()
	newResult := cur != nil && !proto.Equal(cur, *reported)
	if newResult {
		hb.UpdateResult = cur
	}
	// The state of the packages goes only when it changed since the one the
	// hub has (#451): it can list two hundred packages.
	apState := a.aptSnapshot()
	newApt := apState != nil && (a.aptResend.Swap(false) || !proto.Equal(apState, a.aptReported))
	if newApt {
		hb.Apt = apState
	}
	// The security facts go when they changed (#1115).
	facts := a.securityFacts()
	newFacts := facts != nil && !proto.Equal(facts, a.factsReported)
	if newFacts {
		hb.SecurityFacts = facts
	}
	// The package the helper is working on goes when it changed (#871).
	prog := a.aptProgress()
	newProg := prog != nil && !proto.Equal(prog, a.aptProgReported)
	if newProg {
		hb.AptProgress = prog
	}
	appsState := a.appsForHeartbeat(context.Background())
	if appsState != nil {
		hb.Apps = appsState
	}
	// The check of the agent's own units goes only when it changed (units.go).
	unitsMsg := a.unitsForHeartbeat(context.Background())
	if unitsMsg != nil {
		hb.Units = unitsMsg
	}
	// The protection managers go only when they changed (protection.go).
	protMsg := a.protectionForHeartbeat()
	hb.Managers = protMsg
	if err := stream.Send(&agentv1.AgentMessage{Payload: &agentv1.AgentMessage_Heartbeat{Heartbeat: hb}}); err != nil {
		return err
	}
	if appsState != nil {
		a.appsSent(appsState)
	}
	if unitsMsg != nil {
		a.unitsSent(unitsMsg)
	}
	if protMsg != nil {
		a.protectionSent(protMsg)
	}
	if newResult {
		*reported = cur
	}
	if newApt {
		a.aptReported = apState
	}
	if newFacts {
		a.factsReported = facts
	}
	if newProg {
		a.aptProgReported = prog
	}
	return nil
}

// startCollection collects a report beside the loop and hands it back on
// reports, where the loop sends it. The loop also sends the heartbeats, and a
// collector that does not come back (a source stuck in the kernel) must not
// stop them, or the hub would drop the agent as silent. While one collection
// is still running the next is skipped, so stuck ones cannot pile up. A
// failing collector is logged and skipped: it must not take the connection
// down.
func (a *agent) startCollection(ctx context.Context, reports chan<- *agentv1.MetricsReport) {
	if !a.collecting.CompareAndSwap(false, true) {
		if a.stuckLogged.CompareAndSwap(false, true) {
			a.log.Warn("the previous metrics collection has not finished; skipping reports until it does")
		}
		return
	}
	go func() {
		defer a.collecting.Store(false)
		collectCtx, cancel := context.WithTimeout(ctx, collectTimeout)
		defer cancel()
		report, err := a.opts.Collector.Collect(collectCtx)
		a.stuckLogged.Store(false)
		if err != nil {
			a.log.Warn("collecting metrics failed", "err", err)
			return
		}
		select {
		case reports <- report:
		case <-ctx.Done():
		}
	}()
}

func (a *agent) runCommand(cmd *agentv1.Command, heartbeat, metrics *time.Ticker) *agentv1.CommandResult {
	res := &agentv1.CommandResult{CommandId: cmd.GetId()}
	switch k := cmd.GetKind().(type) {
	case *agentv1.Command_Ping:
		res.Success = true
	case *agentv1.Command_SetIntervals:
		h := k.SetIntervals.GetHeartbeatInterval().AsDuration()
		m := k.SetIntervals.GetMetricsInterval().AsDuration()
		// Zero keeps the current interval; anything else must be sane.
		if (h != 0 && h < minInterval) || (m != 0 && m < minInterval) {
			res.Error = fmt.Sprintf("intervals must be at least %v", minInterval)
			break
		}
		if h != 0 {
			heartbeat.Reset(h)
		}
		if m != 0 {
			metrics.Reset(m)
			a.metricsEvery.Store(int64(m))
		}
		res.Success = true
	case *agentv1.Command_SshEnrolledAck:
		return a.ackHandoff(res, k.SshEnrolledAck.GetPublicKey())
	default:
		res.Error = "unsupported command"
	}
	return res
}

func intervalOr(d, fallback time.Duration) time.Duration {
	if d < minInterval {
		return fallback
	}
	return d
}

func (a *agent) applyClusterState(role string, pureHub bool, term uint64, pbHubs []*agentv1.HubEndpoint) error {
	if a.opts.StateDir == "" {
		return nil
	}
	hubs := make([]noderole.HubEndpoint, len(pbHubs))
	for i, h := range pbHubs {
		hubs[i] = noderole.HubEndpoint{
			ID:      h.GetHubId(),
			Address: h.GetAddress(),
		}
	}
	_, err := noderole.NewStore(a.opts.StateDir).ApplyHubState(noderole.Role(role), pureHub, term, hubs)
	return err
}

func (a *agent) applyRevocations(pbRevs []*agentv1.SignedDelegationRevocation) {
	if a.opts.StateDir == "" || a.opts.PinnedCAFingerprint == "" || len(pbRevs) == 0 {
		return
	}
	store := noderole.NewStore(a.opts.StateDir)
	now := time.Now()
	var valid []noderole.RevokedDelegation
	for _, r := range pbRevs {
		rev, err := pki.VerifyDelegationRevocation(&pki.SignedDelegationRevocation{
			Payload:     r.GetPayload(),
			Signature:   r.GetSignature(),
			RootCertDER: r.GetRootCertDer(),
		}, a.opts.PinnedCAFingerprint, now)
		if err != nil {
			a.log.Warn("refused delegation revocation", "err", err)
			continue
		}
		valid = append(valid, noderole.RevokedDelegation{
			SerialHex: rev.SerialHex,
			Term:      rev.Term,
		})
	}
	if len(valid) == 0 {
		return
	}
	if _, err := store.ApplyRevocations(valid); err != nil {
		a.log.Warn("could not store delegation revocations", "err", err)
	}
}

func (a *agent) applySignedAnnouncement(pbAnn *agentv1.SignedHubAnnouncement) {
	if a.opts.StateDir == "" || a.opts.PinnedCAFingerprint == "" || pbAnn == nil {
		return
	}
	store := noderole.NewStore(a.opts.StateDir)
	ann, err := pki.VerifyHubAnnouncement(&pki.SignedHubAnnouncement{
		Payload:   pbAnn.GetPayload(),
		Signature: pbAnn.GetSignature(),
		Chain:     pbAnn.GetChain(),
	}, a.opts.PinnedCAFingerprint, store.IsDelegationRevoked, time.Now())
	if err != nil {
		a.log.Warn("refused signed hub announcement", "err", err)
		return
	}
	if _, err := store.ApplyHubAnnouncement(ann.Term, ann.HubID, ann.Addresses); err != nil {
		a.log.Warn("refused hub announcement state update", "term", ann.Term, "hub_id", ann.HubID, "err", err)
	}
}

func (a *agent) managerHelperSocket() string {
	if a.opts.ManagerRevertSocket != "" {
		return a.opts.ManagerRevertSocket
	}
	if a.managerReverts != nil {
		return a.managerReverts.SocketPath
	}
	return ""
}

func (a *agent) applyConfirmedBackends(ctx context.Context, confirmed map[string]string) {
	for mgr, backend := range confirmed {
		if err := a.applyConfirmedBackend(ctx, mgr, backend); err != nil {
			a.log.Warn("could not apply confirmed manager backend", "manager", mgr, "backend", backend, "err", err)
		}
	}
}

func (a *agent) applyConfirmedBackend(ctx context.Context, managerID, backend string) error {
	if managerID == "" || backend == "" {
		return errors.New("manager and backend are required")
	}
	sock := a.managerHelperSocket()
	if sock == "" {
		return nil
	}
	resp, err := roothelper.NewClient(sock).Call(ctx, managers.OpManagerConfirmBackend, managerID, managers.ConfirmBackendArgs{Backend: backend})
	if err != nil {
		return err
	}
	if !resp.OK {
		return fmt.Errorf("%s: %s", resp.Code, resp.Message)
	}
	return nil
}
