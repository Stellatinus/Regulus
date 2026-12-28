// agents.go is the hub side of the agent-hub contract: agentServer implements
// AgentService. Reading order: AgentInfo, agentServer and session, Connect (the
// handshake: readHello, version checks, register), serve and handle (heartbeats
// and metrics), sendCommand with its pending-result bookkeeping, and reject. See
// docs/code-map.md.

package hub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/fleet"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/pki"
	"github.com/CodexCircle/Regulus/internal/protocol"
	"github.com/CodexCircle/Regulus/internal/update"
)

// Errors returned by SendCommand.
var (
	ErrAgentNotFound     = errors.New("agent is not connected")
	ErrAgentDisconnected = errors.New("agent disconnected before answering")
	// ErrUpdateOnly: the agent is connected only to be updated and gets no
	// other command (see AgentInfo.UpdateOnly).
	ErrUpdateOnly = errors.New("agent is too old for this hub and connected only to be updated")
)

const (
	defaultHeartbeatInterval = 15 * time.Second
	defaultMetricsInterval   = 10 * time.Second
	defaultHelloTimeout      = 10 * time.Second

	// An agent that sends nothing for this many heartbeat intervals is dropped.
	missedHeartbeats = 3
)

// AgentInfo is a snapshot of a connected agent.
type AgentInfo struct {
	ID            string
	Version       string
	System        *agentv1.SystemInfo
	RemoteAddr    string
	ConnectedAt   time.Time
	LastHeartbeat time.Time // zero until the first heartbeat
	LastMetrics   *agentv1.MetricsReport
	// ProtocolVersion is the version negotiated for the connection.
	ProtocolVersion uint32
	// Compat tells how the agent's release relates to the hub's.
	Compat update.Compat
	// UpdateOnly: the agent is too old for this hub and was admitted only to
	// be updated (Welcome.update_only). Its metrics are ignored and the only
	// commands it gets are Ping and ApplyUpdate.
	UpdateOnly bool
	// LegacyCert is true while the agent is connected with a certificate from
	// before certificate kinds (#316): it has no kind, only the organization
	// "Regulus agent". The hub counts them (#322) to tell when the last one
	// is gone. False for the built-in agent.
	LegacyCert bool
	// UpdateResult is the last outcome the update helper wrote on the agent,
	// as the agent sent it in Hello (#337); nil when it sent none (an older
	// agent, or no update was ever installed there).
	UpdateResult *agentv1.UpdateResult
	// SSH is what the agent said about its SSH access in its last heartbeat
	// (nodessh.go).
	SSH SSHReport
	// Power is what the agent said about restarting and shutting the machine
	// down (Heartbeat.power, #705); not Reported from an older agent.
	Power PowerReport
	// OsRelease is what the agent said about the check for a newer release of
	// its distribution (Heartbeat.os_release, #911); not Reported from an older
	// agent. osrelease.go.
	OsRelease OsReleaseReport
	// Apt is the last state of the operating system's packages the agent
	// reported (Heartbeat.apt, #451); nil until it reports one, which is also
	// what an agent older than the field looks like.
	Apt *agentv1.AptState
	// AptAt is when the hub received it.
	AptAt time.Time
	// SecurityFacts are the security facts the agent reported on this
	// connection (Heartbeat.security_facts, #1115); nil until it reports them,
	// which is also what an older agent and a machine without apt look like.
	SecurityFacts *agentv1.SecurityFacts
	// AptProgress is the last progress of an apt operation the agent reported
	// (Heartbeat.apt_progress, #871), and AptProgressAt when the hub received
	// it; nil from an agent that does not report each package.
	AptProgress   *agentv1.AptProgress
	AptProgressAt time.Time
	// Apps is what the node said about its container runtime and its apps
	// (Heartbeat.apps); nil until it says, which is also what an agent older
	// than the field looks like.
	Apps *apps.Overview
	// AppsAt is when the hub received it.
	AppsAt time.Time
	// Units is what the agent said about its own Regulus units in its last
	// heartbeat that carried it (Heartbeat.units, #643, #707, #791); nil until
	// it says, which is also what an agent older than the field looks like: the
	// dashboard shows "not reported", never "ok". units.go.
	Units *UnitsReport
	// Inventory is what the agent said about its inventory on this
	// connection (inventory.go); not Reported from an agent older than #62.
	Inventory InventoryReport
	// SupportsClusterState is true when the agent reported in Hello that it
	// understands Welcome.role, pure_hub, term and hubs (#1071).
	SupportsClusterState bool
	// NodeRole is the role assigned to this node by the hub registry when
	// SupportsClusterState is true; empty ("not reported") for older agents.
	NodeRole string
	// SupportsConfirmedBackends is true when the agent reported in Hello that
	// it applies confirmed manager backends (#1300).
	SupportsConfirmedBackends bool
	// SupportsAppRollback is true when the agent reported in Hello that it can
	// roll an app back (#1342).
	SupportsAppRollback bool
	// SupportsAppInstance is true when the agent reported in Hello that it
	// reads AppRequest.instance (#1362).
	SupportsAppInstance bool
	// FailoverCapable is true when the agent reported in Hello that it
	// verifies signed hub announcements and delegation revocations (#1074).
	// False when the agent did not report it (older release).
	FailoverCapable bool
	// SupportsWakeOnLan is true when the agent reported in Hello that it
	// understands Command.wake_on_lan (#706).
	SupportsWakeOnLan bool
}

// Rejection is the last time the hub refused an enrolled agent because its
// version cannot work with this hub. The dashboard shows it until the agent
// connects.
type Rejection struct {
	At      time.Time
	Version string
	Message string
}

// agentServer implements the hub side of the agent contract and keeps the
// registry of connected agents in memory.
type agentServer struct {
	agentv1.UnimplementedAgentServiceServer

	log               *slog.Logger
	heartbeatInterval time.Duration
	metricsInterval   time.Duration
	helloTimeout      time.Duration

	metrics *metricsStore
	events  *broker
	// stats counts the reports for GET /metrics (#389); may be nil.
	stats *Stats

	// hubVersion is the release of the hub, to judge the release of agents.
	hubVersion string

	// files, if set, serves the cached release to the agents (FetchUpdate).
	files updateFiles

	// seen, if set, is told when an agent connects and when it goes away. It
	// must not wait: it runs on the handshake (the hub queues the write, see
	// seen.go).
	seen func(info AgentInfo, at time.Time)

	// gone, if set, is told when an agent has no session any more (not when
	// it is replaced by a new one). Like seen it must not wait (#382).
	gone func(agentID string)

	// disks, if set, is told the physical disks an agent reported, when they
	// changed since its last report (#148). Like seen it must not wait.
	disks func(agentID string, disks []*agentv1.PhysicalDisk, at time.Time)
	// inventory, if set, is told every inventory snapshot or header (#62).
	// Like seen it must not wait.
	inventory func(agentID string, snap *agentv1.InventorySnapshot, at time.Time)
	// smart stores a disk health report (smart.go), off the stream. Nil
	// drops the reports.
	smart     func(agentID string, rep *agentv1.SmartReport, at time.Time)
	diskUsage func(agentID string, rep *agentv1.DiskUsageReport, at time.Time)
	layers    diskLayersStore
	// history, when set, takes every report into the stored history (#405).
	history *metricsHistory
	// renew, when set, gives an agent a new certificate (RenewCertificate, #128).
	renew func(ctx context.Context, who pki.Identity, csrDER []byte) (fleet.Renewed, error)
	// pairReplication exchanges a promotion token for delegation + replication certs (#1073).
	pairReplication func(ctx context.Context, req *agentv1.PairReplicationRequest) (*agentv1.PairReplicationResponse, error)
	// onManagerRevert is called when an agent reports a commit-confirmed revert outcome (#1299, #1333).
	// It returns true when any required audit row has been persisted.
	onManagerRevert func(agentID string, ev *agentv1.ManagerRevertEvent) bool
	// protection stores latest protection manager states per node (#762);
	// its writes are queued with background, never run on the agent's stream
	// (nil: run at once, tests).
	protection *protectionStore
	background func(key string, w seenWrite)
	// notifyRelay delivers notifications published by enrolled nodes (#729).
	notifyRelay *NotificationRelay
	// promote tracks pending promotion requests and autonomous opt-in facts (#105).
	promote *PromoteManager
	// sshEnrolled, when set, stores the SSH access an agent handed over and
	// returns the public key to confirm to it; sshOff is told that an agent
	// reports its SSH access off (nodessh.go). Neither is called for an
	// update-only session.
	sshEnrolled func(ctx context.Context, agentID string, e *agentv1.SshEnrolled) (string, error)
	sshOff      func(ctx context.Context, agentID string)
	// sshGap is the least time between two handovers of one connection, in
	// nanoseconds (an atomic so that a test can change it).
	sshGap atomic.Int64
	// tunnels are the tunnels of the SSH terminal issued to agents and not
	// yet claimed, and the count of the live ones (tunnel.go).
	tunnels *tunnelRegistry

	// connChanged, when set, is told when an agent connects (true) or its last
	// session ends (false): what the hub remembers about a stop it was asked
	// for follows it (power.go). It must not block.
	connChanged func(agentID string, connected bool)

	// connFailed, when set, is told that a server with a verified identity
	// tried to connect and was not let in (#706). It must not block.
	connFailed func(agentID, reason string)

	// clusterState, when set, returns the node role, pure_hub, term and ordered
	// hub list for agentID (#1071).
	clusterState func(agentID string) (role string, pureHub bool, term uint64, hubs []*agentv1.HubEndpoint)

	// appRelay forwards App API calls from remote-node agents over mTLS (#1103).
	appRelay func(ctx context.Context, req *agentv1.AppRelayRequest) (*agentv1.AppRelayResponse, error)
	// tuf reads the Sigstore TUF metadata relayed to offline agents by
	// FetchTufMetadata (#363).
	tuf tufRelay

	// maintenance is set while the hub moves its database (#124): new
	// streams are refused with Unavailable and the open ones were ended, so
	// no agent writes to the database during the copy.
	maintenance atomic.Bool

	mu       sync.Mutex
	sessions map[string]*session
	rejected map[string]Rejection // by agent id, only for agents with a certificate
	// watchers get every connection and disconnection of an agent (watch).
	watchers map[string][]chan connEvent
}

// connEvent is a connection (Connected) or a disconnection of an agent.
type connEvent struct {
	Info      AgentInfo
	Connected bool
}

// watch reports every connection and disconnection of agent id from now on,
// until stop is called. A rollout uses it so that a short session (an agent
// that connects with the new version and is rolled back a moment later) is
// not missed between two looks at the registry (#211). An event is dropped
// when the watcher is far behind; the registry is still there to look at.
func (s *agentServer) watch(id string) (events <-chan connEvent, stop func()) {
	ch := make(chan connEvent, 32)
	s.mu.Lock()
	if s.watchers == nil {
		s.watchers = map[string][]chan connEvent{}
	}
	s.watchers[id] = append(s.watchers[id], ch)
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.watchers[id] = slices.DeleteFunc(s.watchers[id], func(c chan connEvent) bool { return c == ch })
		if len(s.watchers[id]) == 0 {
			delete(s.watchers, id)
		}
	}
}

// notifyLocked tells the watchers of an agent; the caller holds mu.
func (s *agentServer) notifyLocked(ev connEvent) {
	for _, ch := range s.watchers[ev.Info.ID] {
		select {
		case ch <- ev:
		default:
		}
	}
}

// updateFiles opens the files of a cached release; *update.Stager implements it.
type updateFiles interface {
	Open(version, name string) (*os.File, int64, error)
}

// session is one connected agent.
type session struct {
	info AgentInfo // guarded by agentServer.mu

	out      chan *agentv1.HubMessage
	replaced chan struct{} // closed when a newer connection takes over the agent id
	revoked  chan struct{} // closed when the agent is revoked
	revokeMu sync.Once
	// paused is closed when the hub goes into maintenance (#124): the stream
	// ends with Unavailable and the agent connects again by itself.
	paused    chan struct{}
	pauseOnce sync.Once
	done      chan struct{} // closed when the stream ends

	pendingMu sync.Mutex
	pending   map[string]chan *agentv1.CommandResult
	nextCmd   uint64

	lastReport    time.Time // when the last metrics report was accepted (serve goroutine only)
	lastSmart     time.Time // when the last disk health report was accepted (serve goroutine only)
	lastDiskUsage time.Time // when the last disk usage report was accepted (serve goroutine only)
	diskSig       string    // the last physical-disk report, to write only a change
	// diskRecheck makes the next report of the disks be written even when it
	// did not change (set by another goroutine, see recheckDisks).
	diskRecheck atomic.Bool
	reportsLogd bool // a dropped or cut report was already logged for this stream

	// Replayed reports (replay.go), serve goroutine only: the minute the
	// session started (Unix seconds; replays must be older), the agent's
	// clock offset from its last heartbeat, the limits, and the previous
	// replayed report for the network rates.
	liveFrom     int64
	clockOffset  time.Duration
	replayCount  int
	replayTokens float64
	replayAt     time.Time
	lastReplay   *MetricsSample

	// The SSH handover and state (nodessh.go). sshLastEnroll and sshOffDone
	// belong to the serve goroutine; sshBusy is set while a handover is stored.
	sshLastEnroll time.Time
	sshOffDone    bool
	sshBusy       atomic.Bool
}

func newAgentServer(log *slog.Logger) *agentServer {
	s := &agentServer{
		log:               log,
		heartbeatInterval: defaultHeartbeatInterval,
		metricsInterval:   defaultMetricsInterval,
		helloTimeout:      defaultHelloTimeout,
		metrics:           newMetricsStore(defaultMetricsRetention),
		events:            newBroker(),
		sessions:          map[string]*session{},
		rejected:          map[string]Rejection{},
		tunnels:           newTunnelRegistry(),
	}
	s.sshGap.Store(int64(defaultSSHEnrollGap))
	return s
}

// Connect serves one agent stream: registration, then heartbeats, metrics and
// commands until the stream ends.
func (s *agentServer) Connect(stream grpc.BidiStreamingServer[agentv1.AgentMessage, agentv1.HubMessage]) error {
	ctx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	if s.maintenance.Load() {
		s.noteFailedConnection(ctx, failureHubMaintenance)
		return status.Error(codes.Unavailable, errMaintenanceAgent)
	}

	hello, err := s.readHello(ctx, stream)
	if err != nil {
		return err
	}
	sanitizeHello(hello)
	negotiated, ok := protocol.Negotiate(hello.GetMinProtocolVersion(), hello.GetProtocolVersion())
	compat := update.CheckCompat(s.hubVersion, hello.GetAgentVersion())
	// An agent that is too old for this hub (its release, or the protocols it
	// speaks) is not turned away when it is enrolled: it is admitted to the
	// update contract only, so that it can be brought up to date from the
	// dashboard, however long it was off (#212). An agent that is newer than
	// the hub, or that has no certificate, is refused as before.
	updateOnly := false
	if !ok || compat == update.CompatTooOld {
		_, enrolled := identityFrom(ctx)
		if v, uok := protocol.NegotiateUpdateOnly(hello.GetMinProtocolVersion(), hello.GetProtocolVersion()); enrolled && uok {
			negotiated, ok, updateOnly = v, true, true
		}
	}
	if !ok {
		msg := fmt.Sprintf("protocol version %d is not supported by this hub (supported: %d to %d): update the agent", hello.GetProtocolVersion(), protocol.MinSupported, protocol.Version)
		if hello.GetProtocolVersion() > protocol.Version {
			msg = fmt.Sprintf("the agent needs protocol version %d or newer but this hub speaks %d to %d: update the hub first", max(hello.GetMinProtocolVersion(), hello.GetProtocolVersion()), protocol.MinSupported, protocol.Version)
		}
		return s.reject(ctx, stream, hello, &agentv1.Reject{
			Reason:             agentv1.Reject_REASON_UNSUPPORTED_PROTOCOL_VERSION,
			Message:            msg,
			MinProtocolVersion: protocol.MinSupported,
			MaxProtocolVersion: protocol.Version,
		})
	}
	if compat == update.CompatTooOld && !updateOnly {
		return s.reject(ctx, stream, hello, &agentv1.Reject{
			Reason:             agentv1.Reject_REASON_AGENT_TOO_OLD,
			Message:            fmt.Sprintf("agent version %s is too far behind this hub (%s): only the same release series and the previous one are supported; update the agent", hello.GetAgentVersion(), s.hubVersion),
			MinProtocolVersion: protocol.MinSupported,
			MaxProtocolVersion: protocol.Version,
		})
	}

	id := hello.GetAgentId()
	if who, ok := identityFrom(ctx); ok {
		// A remote agent is who its certificate says, whatever Hello claims.
		if id != "" && id != who.ID {
			s.noteFailedConnection(ctx, failureIDMismatch)
			return stream.Send(&agentv1.HubMessage{Payload: &agentv1.HubMessage_Reject{Reject: &agentv1.Reject{
				Reason:  agentv1.Reject_REASON_UNAUTHORIZED,
				Message: "the agent id does not match the client certificate",
			}}})
		}
		id = who.ID
	}
	if id == "" {
		if id, err = newAgentID(); err != nil {
			return status.Errorf(codes.Internal, "cannot assign an agent id: %v", err)
		}
	}
	sess := s.registerWithRemote(id, hello, negotiated, compat, updateOnly, peerHost(ctx))
	defer s.unregister(sess)
	if who, ok := identityFrom(ctx); ok && who.Legacy {
		s.markLegacy(sess)
		s.log.Warn("agent connected with a legacy certificate (no kind, issued before #316): it still works, and is counted in GET /api/certificates (legacy_agents) until its certificate is replaced", "agent", id)
	}
	welcome := &agentv1.Welcome{
		ProtocolVersion:          negotiated,
		AgentId:                  id,
		HeartbeatInterval:        durationpb.New(s.heartbeatInterval),
		MetricsInterval:          durationpb.New(s.metricsInterval),
		SupportsManagerRevertAck: true,
	}
	if w := s.replayWindowFor(); w > 0 && !updateOnly {
		welcome.ReplayWindow = durationpb.New(w)
	}
	if hello.GetSupportsClusterState() && !updateOnly {
		role, pureHub, term, hubs := s.clusterStateFor(id)
		welcome.Role = role
		welcome.PureHub = pureHub
		welcome.Term = term
		welcome.Hubs = hubs
		s.mu.Lock()
		sess.info.NodeRole = role
		s.mu.Unlock()
	}
	if hello.GetSupportsConfirmedBackends() && s.protection != nil && !updateOnly {
		// The Welcome does not wait for a blocked database (#218): without an
		// answer the node keeps what its helper saved, and unknown refuses.
		readCtx, cancel := context.WithTimeout(ctx, confirmedBackendsWait)
		defer cancel()
		if confirmed, err := s.protection.ConfirmedBackends(readCtx, id); err == nil && len(confirmed) > 0 {
			welcome.ConfirmedBackends = confirmed
		}
	}
	if updateOnly {
		welcome.UpdateOnly = true
		welcome.Notice = fmt.Sprintf("agent version %s is too far behind this hub (%s); it is connected only to be updated: update it from the Updates page", hello.GetAgentVersion(), s.hubVersion)
		s.log.Warn("agent connected for an update only", "agent", id, "version", hello.GetAgentVersion(), "protocol_version", negotiated, "host", hello.GetSystem().GetHostname())
	} else {
		s.log.Info("agent connected", "agent", id, "version", hello.GetAgentVersion(), "host", hello.GetSystem().GetHostname())
	}

	if err := stream.Send(&agentv1.HubMessage{Payload: &agentv1.HubMessage_Welcome{Welcome: welcome}}); err != nil {
		return err
	}

	return s.serve(ctx, stream, sess)
}

// readHello waits for the first message, which must be Hello.
func (s *agentServer) readHello(ctx context.Context, stream grpc.BidiStreamingServer[agentv1.AgentMessage, agentv1.HubMessage]) (*agentv1.Hello, error) {
	type result struct {
		msg *agentv1.AgentMessage
		err error
	}
	resc := make(chan result, 1)
	go func() {
		msg, err := stream.Recv()
		resc <- result{msg, err}
	}()

	timer := time.NewTimer(s.helloTimeout)
	defer timer.Stop()
	select {
	case r := <-resc:
		if r.err != nil {
			return nil, r.err
		}
		hello := r.msg.GetHello()
		if hello == nil {
			return nil, status.Error(codes.InvalidArgument, "the first message must be Hello")
		}
		return hello, nil
	case <-timer.C:
		return nil, status.Error(codes.DeadlineExceeded, "no Hello received")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// serve runs the message loop of a registered agent. Only this goroutine sends
// on the stream, which gRPC requires.
func (s *agentServer) serve(ctx context.Context, stream grpc.BidiStreamingServer[agentv1.AgentMessage, agentv1.HubMessage], sess *session) error {
	msgs := make(chan *agentv1.AgentMessage)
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

	idle := time.NewTimer(missedHeartbeats * s.heartbeatInterval)
	defer idle.Stop()

	for {
		select {
		case msg := <-msgs:
			if !idle.Stop() {
				select {
				case <-idle.C:
				default:
				}
			}
			idle.Reset(missedHeartbeats * s.heartbeatInterval)
			if err := s.handleMsg(sess, msg, stream.Send); err != nil {
				return err
			}
		case out := <-sess.out:
			if err := stream.Send(out); err != nil {
				return err
			}
		case err := <-recvErr:
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		case <-idle.C:
			s.log.Warn("dropping agent that stopped sending", "agent", sess.info.ID)
			return status.Error(codes.DeadlineExceeded, "no message received from the agent")
		case <-sess.replaced:
			return status.Error(codes.AlreadyExists, "replaced by a newer connection of the same agent")
		case <-sess.revoked:
			return status.Error(codes.PermissionDenied, "this agent was revoked")
		case <-sess.paused:
			return status.Error(codes.Unavailable, errMaintenanceAgent)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (s *agentServer) handle(sess *session, msg *agentv1.AgentMessage) error {
	return s.handleMsg(sess, msg, nil)
}

func (s *agentServer) handleMsg(sess *session, msg *agentv1.AgentMessage, send func(*agentv1.HubMessage) error) error {
	switch p := msg.GetPayload().(type) {
	case *agentv1.AgentMessage_Heartbeat:
		now := time.Now()
		res := p.Heartbeat.GetUpdateResult()
		keep := sanitizeUpdateResult(res)
		apState := p.Heartbeat.GetApt()
		if sess.info.UpdateOnly || !sanitizeApt(apState) {
			apState = nil
		}
		sess.noteClock(p.Heartbeat, now)
		s.mu.Lock()
		sess.info.LastHeartbeat = now
		// The SSH report goes in under the same lock as the heartbeat time:
		// SSHStatus reads "a heartbeat came" and "SSH was reported" together,
		// and seeing the first without the second reads as an agent too old
		// for SSH (a 409 for a moment).
		s.storeSSHReportLocked(sess, p.Heartbeat.GetSshAccess())
		if apState != nil {
			sess.info.Apt, sess.info.AptAt = apState, now
		}
		if f := p.Heartbeat.GetSecurityFacts(); f != nil && !sess.info.UpdateOnly {
			sess.info.SecurityFacts = f
		}
		if pr := p.Heartbeat.GetAptProgress(); pr != nil && !sess.info.UpdateOnly && sanitizeAptProgress(pr) {
			sess.info.AptProgress, sess.info.AptProgressAt = pr, now
		}
		if keep && !proto.Equal(sess.info.UpdateResult, res) {
			// The helper wrote a new result while this session lives (#411):
			// a rollout waiting for this server reads it as an event.
			sess.info.UpdateResult = res
			s.notifyLocked(connEvent{Info: sess.info, Connected: true})
		}
		s.mu.Unlock()
		s.events.publish(heartbeatEvent{Type: "agent.heartbeat", ID: sess.info.ID, At: now.UTC()})
		s.noteSSHAccess(sess, p.Heartbeat.GetSshAccess())
		s.notePower(sess, p.Heartbeat.GetPower())
		s.noteOsRelease(sess, p.Heartbeat.GetOsRelease())
		s.noteApps(sess, p.Heartbeat.GetApps(), now)
		s.noteManagers(sess, p.Heartbeat.GetManagers(), now)
		s.noteUnits(sess, p.Heartbeat.GetUnits(), now)
		if s.promote != nil {
			s.promote.NoteAutonomous(sess.info.ID, p.Heartbeat.GetAcceptPromotionAutonomously())
		}
	case *agentv1.AgentMessage_SshEnrolled:
		s.startSSHEnrolled(sess, p.SshEnrolled)
	case *agentv1.AgentMessage_Metrics:
		if sess.info.UpdateOnly {
			// Its reports are in a format this hub may no longer read right;
			// an update-only session carries nothing but the update.
			return nil
		}
		if p.Metrics.GetReplayed() {
			// Not live: the stored history only, with limits of its own.
			s.handleReplay(sess, p.Metrics)
			return nil
		}
		now := time.Now()
		if reportTooSoon(sess.lastReport, now, s.metricsInterval) {
			s.logReportProblem(sess, "an agent sends metrics faster than the interval; extra reports are dropped")
			s.stats.reportRejected()
			return nil
		}
		s.stats.reportReceived()
		sess.lastReport = now
		markLegacyAgentCPU(p.Metrics, sess.info.Version)
		if sanitizeReport(p.Metrics) {
			s.logReportProblem(sess, "an agent report listed too many disks or interfaces; the rest was cut")
		}
		// An older agent may still report the plugins it runs: plugins are on the
		// hubs only (#566). Fields 7 and 8 are reserved in the protocol, so what
		// such an agent sends arrives as unknown fields, which are never read,
		// stored or shown (#662).
		//
		// The physical disks go to the disks table when they change, not into
		// the metrics history.
		physical := p.Metrics.GetPhysicalDisks()
		p.Metrics.PhysicalDisks, p.Metrics.DiskIdentityVersion = nil, 0
		layers := p.Metrics.GetDiskLayers()
		p.Metrics.DiskLayers, p.Metrics.DiskLayersVersion = nil, 0
		if len(layers) > 0 {
			s.layers.set(sess.info.ID, layers)
		}
		if s.disks != nil && len(physical) > 0 {
			if sig := disksSignature(physical); sig != sess.diskSig || sess.diskRecheck.Swap(false) {
				sess.diskSig = sig
				s.disks(sess.info.ID, physical, now)
			}
		}
		s.mu.Lock()
		sess.info.LastMetrics = p.Metrics
		s.mu.Unlock()
		if sample, prev := s.metrics.add(sess.info.ID, p.Metrics); sample.Report != nil {
			point := toPoint(sample, prev)
			s.events.publish(metricsEvent{Type: "agent.metrics", ID: sess.info.ID, Point: point})
			s.history.record(sess.info.ID, sample.At, point)
		}
	case *agentv1.AgentMessage_Inventory:
		s.noteInventory(sess, p.Inventory, time.Now())
	case *agentv1.AgentMessage_Smart:
		// The health of the disks (#149): kept off the stream, at most one
		// report a minute per stream.
		now := time.Now()
		if sess.info.UpdateOnly || s.smart == nil || p.Smart == nil {
			return nil
		}
		if !sess.lastSmart.IsZero() && now.Sub(sess.lastSmart) < smartMinGap {
			s.logReportProblem(sess, "an agent sends disk health reports faster than once a minute; extra reports are dropped")
			return nil
		}
		sess.lastSmart = now
		if sanitizeSmart(p.Smart) {
			s.logReportProblem(sess, "a disk health report listed too many disks or values; the rest was cut")
		}
		s.smart(sess.info.ID, p.Smart, now)
	case *agentv1.AgentMessage_DiskUsage:
		now := time.Now()
		if sess.info.UpdateOnly || s.diskUsage == nil || p.DiskUsage == nil {
			return nil
		}
		if !sess.lastDiskUsage.IsZero() && now.Sub(sess.lastDiskUsage) < diskUsageMinGap {
			s.logReportProblem(sess, "an agent sends disk usage reports too frequently; extra reports are dropped")
			return nil
		}
		sess.lastDiskUsage = now
		if sanitizeDiskUsage(p.DiskUsage) {
			s.logReportProblem(sess, "a disk usage report listed too many disks or services; the rest was cut")
		}
		s.diskUsage(sess.info.ID, p.DiskUsage, now)
	case *agentv1.AgentMessage_CommandResult:
		sess.deliver(p.CommandResult)
	case *agentv1.AgentMessage_ManagerRevert:
		if p.ManagerRevert != nil {
			if ack := s.handleManagerRevert(sess, p.ManagerRevert); ack != nil && send != nil {
				return send(ack)
			}
		}
	case *agentv1.AgentMessage_Hello:
		return status.Error(codes.InvalidArgument, "Hello was already received")
	}
	return nil
}

func (s *agentServer) handleManagerRevert(sess *session, ev *agentv1.ManagerRevertEvent) *agentv1.HubMessage {
	if ev.GetError() != "" {
		s.log.Error("agent commit-confirmed revert failed: change remains in place",
			"agent", sess.info.ID,
			"manager", ev.GetManager(),
			"change_id", ev.GetChangeId(),
			"outcome", ev.GetOutcome(),
			"err", ev.GetError(),
		)
	} else {
		s.log.Info("agent commit-confirmed change ended",
			"agent", sess.info.ID,
			"manager", ev.GetManager(),
			"change_id", ev.GetChangeId(),
			"outcome", ev.GetOutcome(),
		)
	}
	ok := true
	if s.onManagerRevert != nil {
		ok = s.onManagerRevert(sess.info.ID, ev)
	}
	if !ok || ev.GetSeq() == 0 {
		return nil
	}
	return &agentv1.HubMessage{
		Payload: &agentv1.HubMessage_ManagerRevertAck{
			ManagerRevertAck: &agentv1.ManagerRevertAck{Seq: ev.GetSeq()},
		},
	}
}

// logReportProblem logs once per stream, so that a misbehaving agent cannot
// fill the log either.
func (s *agentServer) logReportProblem(sess *session, msg string) {
	if sess.reportsLogd {
		return
	}
	sess.reportsLogd = true
	s.log.Warn(msg, "agent", sess.info.ID)
}

// clusterStateFor is what agentID is told about the cluster. Without a registry
// every node is in a new group, at term 1 (0108).
func (s *agentServer) clusterStateFor(agentID string) (role string, pureHub bool, term uint64, hubs []*agentv1.HubEndpoint) {
	if s.clusterState != nil {
		return s.clusterState(agentID)
	}
	if agentID == BuiltinAgentID {
		return "hub", false, 1, nil
	}
	return "agent", false, 1, nil
}

// markLegacy records that the agent connected with a legacy certificate.
func (s *agentServer) markLegacy(sess *session) {
	s.mu.Lock()
	sess.info.LegacyCert = true
	s.mu.Unlock()
}

// noteFailedConnection reports a refused connection of the server whose
// certificate the stream carries (#706).
func (s *agentServer) noteFailedConnection(ctx context.Context, reason string) {
	if who, ok := identityFrom(ctx); ok && s.connFailed != nil {
		s.connFailed(who.ID, reason)
	}
}

// register adds the agent to the registry. A previous connection with the same
// id is replaced: an agent that reconnects after a network failure must not be
// blocked by its own stale stream.
func (s *agentServer) register(id string, hello *agentv1.Hello, negotiated uint32, compat update.Compat, updateOnly bool) *session {
	return s.registerWithRemote(id, hello, negotiated, compat, updateOnly, "")
}

func (s *agentServer) registerWithRemote(id string, hello *agentv1.Hello, negotiated uint32, compat update.Compat, updateOnly bool, remoteAddr string) *session {
	connected := time.Now()
	sess := &session{
		liveFrom: connected.Unix() / 60 * 60,
		info: AgentInfo{
			ID:                        id,
			Version:                   hello.GetAgentVersion(),
			System:                    hello.GetSystem(),
			RemoteAddr:                remoteAddr,
			ConnectedAt:               connected,
			ProtocolVersion:           negotiated,
			Compat:                    compat,
			UpdateOnly:                updateOnly,
			UpdateResult:              hello.GetUpdateResult(),
			SupportsClusterState:      hello.GetSupportsClusterState(),
			FailoverCapable:           hello.GetFailoverCapable(),
			SupportsConfirmedBackends: hello.GetSupportsConfirmedBackends(),
			SupportsAppRollback:       hello.GetSupportsAppRollback(),
			SupportsAppInstance:       hello.GetSupportsAppInstance(),
			SupportsWakeOnLan:         hello.GetSupportsWakeOnLan(),
		},
		out:      make(chan *agentv1.HubMessage),
		replaced: make(chan struct{}),
		revoked:  make(chan struct{}),
		paused:   make(chan struct{}),
		done:     make(chan struct{}),
		pending:  map[string]chan *agentv1.CommandResult{},
	}

	s.mu.Lock()
	old := s.sessions[id]
	s.sessions[id] = sess
	if s.maintenance.Load() { // went into maintenance during the handshake
		sess.pauseOnce.Do(func() { close(sess.paused) })
	}
	delete(s.rejected, id)
	s.notifyLocked(connEvent{Info: sess.info, Connected: true})
	s.mu.Unlock()

	if old != nil {
		close(old.replaced)
	}
	s.events.publish(agentEvent{Type: "agent.connected", Agent: toAgentJSON(sess.info, time.Now(), s.staleAfter())})
	if s.seen != nil {
		s.seen(sess.info, time.Now())
	}
	if s.connChanged != nil {
		s.connChanged(sess.info.ID, true)
	}
	// The agent sends its protection states again on a new connection; one that
	// no longer detects them must not leave the old ones standing (UX-2).
	if !updateOnly {
		s.storeProtection(id, nil, connected)
	}
	return sess
}

// connected reports whether the agent has a session now. An agent connected
// only to be updated sends no disks and does not count.
func (s *agentServer) connected(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[id]
	return sess != nil && !sess.info.UpdateOnly
}

// recheckDisks makes the agent's next report of its disks be written even if
// it is the same as the last one (#382).
func (s *agentServer) recheckDisks(id string) {
	s.mu.Lock()
	sess := s.sessions[id]
	s.mu.Unlock()
	if sess != nil {
		sess.diskRecheck.Store(true)
	}
}

// errMaintenanceAgent is what an agent is told while the hub moves its
// database. Unavailable makes it retry with its usual backoff.
const errMaintenanceAgent = "the hub is in maintenance (moving its database): connect again later"

// pause ends every agent stream and refuses new ones until resume (#124).
func (s *agentServer) pause() {
	s.maintenance.Store(true)
	s.mu.Lock()
	sessions := make([]*session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessions = append(sessions, sess)
	}
	s.mu.Unlock()
	for _, sess := range sessions {
		sess.pauseOnce.Do(func() { close(sess.paused) })
	}
}

// resume lets agents connect again.
func (s *agentServer) resume() { s.maintenance.Store(false) }

// disconnect ends the connection of a revoked agent.
func (s *agentServer) disconnect(id string) {
	s.mu.Lock()
	sess := s.sessions[id]
	s.mu.Unlock()
	if sess != nil {
		sess.revokeMu.Do(func() { close(sess.revoked) })
	}
}

// staleAfter is how long an agent may stay silent before it is reported as
// stale: two heartbeat intervals, so one lost heartbeat is tolerated.
func (s *agentServer) staleAfter() time.Duration {
	return 2 * s.heartbeatInterval
}

func (s *agentServer) unregister(sess *session) {
	close(sess.done)
	s.mu.Lock()
	gone := s.sessions[sess.info.ID] == sess
	if gone {
		delete(s.sessions, sess.info.ID)
		s.notifyLocked(connEvent{Info: sess.info})
	}
	s.mu.Unlock()
	s.log.Info("agent disconnected", "agent", sess.info.ID)
	if s.seen != nil {
		s.mu.Lock()
		info := sess.info
		s.mu.Unlock()
		s.seen(info, time.Now())
	}
	if gone && s.connChanged != nil {
		s.connChanged(sess.info.ID, false)
	}
	if gone { // a replaced connection leaves the agent connected through the new one
		s.events.publish(goneEvent{Type: "agent.disconnected", ID: sess.info.ID})
		if s.gone != nil {
			s.gone(sess.info.ID)
		}
	}
}

// agents returns a snapshot of the connected agents, ordered by id.
func (s *agentServer) agents() []AgentInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := make([]AgentInfo, 0, len(s.sessions))
	for _, sess := range s.sessions {
		list = append(list, sess.info)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return list
}

// metricsHistory returns the recent metrics of an agent, oldest first. known is
// false when the hub has never seen the agent.
func (s *agentServer) metricsHistory(agentID string) (samples []MetricsSample, known bool) {
	s.mu.Lock()
	_, connected := s.sessions[agentID]
	s.mu.Unlock()
	return s.metrics.history(agentID), connected || s.metrics.known(agentID)
}

// sendCommand sends cmd to the agent and waits for its result. The command id
// is assigned here and overrides cmd.Id.
func (s *agentServer) sendCommand(ctx context.Context, agentID string, cmd *agentv1.Command) (*agentv1.CommandResult, error) {
	s.mu.Lock()
	sess := s.sessions[agentID]
	s.mu.Unlock()
	if sess == nil {
		return nil, ErrAgentNotFound
	}

	id, resc := sess.addPending()
	defer sess.removePending(id)

	if sess.info.UpdateOnly {
		switch cmd.GetKind().(type) {
		case *agentv1.Command_Ping, *agentv1.Command_ApplyUpdate:
		default:
			return nil, ErrUpdateOnly
		}
	}
	if _, isCluster := cmd.GetKind().(*agentv1.Command_UpdateClusterState); isCluster && !sess.info.SupportsClusterState {
		return nil, status.Error(codes.FailedPrecondition, "agent does not support cluster state updates")
	}
	if _, isConfirm := cmd.GetKind().(*agentv1.Command_ConfirmManagerBackend); isConfirm && !sess.info.SupportsConfirmedBackends {
		return nil, status.Error(codes.FailedPrecondition, "agent does not support confirmed manager backends")
	}
	if _, isWake := cmd.GetKind().(*agentv1.Command_WakeOnLan); isWake && !sess.info.SupportsWakeOnLan {
		return nil, status.Error(codes.FailedPrecondition, "agent does not support Wake-on-LAN")
	}
	out := &agentv1.Command{Id: id, Kind: cmd.GetKind()}
	select {
	case sess.out <- &agentv1.HubMessage{Payload: &agentv1.HubMessage_Command{Command: out}}:
	case <-sess.done:
		return nil, ErrAgentDisconnected
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	select {
	case res := <-resc:
		return res, nil
	case <-sess.done:
		return nil, ErrAgentDisconnected
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (sess *session) addPending() (string, chan *agentv1.CommandResult) {
	sess.pendingMu.Lock()
	defer sess.pendingMu.Unlock()
	sess.nextCmd++
	id := fmt.Sprintf("cmd-%d", sess.nextCmd)
	ch := make(chan *agentv1.CommandResult, 1)
	sess.pending[id] = ch
	return id, ch
}

func (sess *session) removePending(id string) {
	sess.pendingMu.Lock()
	delete(sess.pending, id)
	sess.pendingMu.Unlock()
}

func (sess *session) deliver(res *agentv1.CommandResult) {
	sess.pendingMu.Lock()
	ch := sess.pending[res.GetCommandId()]
	sess.pendingMu.Unlock()
	if ch == nil {
		return // late or unknown result
	}
	select {
	case ch <- res:
	default:
	}
}

func newAgentID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "agent-" + hex.EncodeToString(b), nil
}

// reject tells the agent why it is refused, remembers it for the dashboard when
// the agent is known by its certificate, and ends the stream.
func (s *agentServer) reject(ctx context.Context, stream grpc.BidiStreamingServer[agentv1.AgentMessage, agentv1.HubMessage], hello *agentv1.Hello, r *agentv1.Reject) error {
	s.log.Warn("rejecting agent", "reason", r.GetReason().String(), "protocol_version", hello.GetProtocolVersion(), "agent_version", hello.GetAgentVersion())
	if who, ok := identityFrom(ctx); ok {
		s.mu.Lock()
		if len(s.rejected) < maxRejections {
			s.rejected[who.ID] = Rejection{At: time.Now(), Version: hello.GetAgentVersion(), Message: r.GetMessage()}
		}
		s.mu.Unlock()
	}
	return stream.Send(&agentv1.HubMessage{Payload: &agentv1.HubMessage_Reject{Reject: r}})
}

// maxRejections bounds the memory used to remember refused agents.
const maxRejections = 1000

// Rejection returns why an enrolled agent was last refused, if it has not
// connected since.
func (s *agentServer) rejection(id string) (Rejection, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rejected[id]
	return r, ok
}

// notePower takes what an agent said about the power commands in a heartbeat.
// The reason is cut to the words the hub knows.
func (s *agentServer) notePower(sess *session, p *agentv1.PowerState) {
	if p == nil || sess.info.UpdateOnly {
		return
	}
	reason := ""
	switch p.GetReason() {
	case "no_helper", "disabled":
		reason = p.GetReason()
	}
	s.mu.Lock()
	sess.info.Power = PowerReport{Reported: true, Available: p.GetAvailable(), Reason: reason}
	s.mu.Unlock()
}
