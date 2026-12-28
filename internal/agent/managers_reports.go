package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/protocol"
)

// The outcomes of commit-confirmed changes wait on disk until the hub
// acknowledges them (#1333). When connected to an older hub that does not
// set Welcome.supports_manager_revert_ack, the evidence falls back to the
// connection outliving reportSettle (#1312).
const (
	reportSettle = protocol.KeepaliveTime + protocol.KeepaliveTimeout + 5*time.Second
	// reportsFile is in a directory of its own: the pending store reads every
	// *.json beside it as a revert plan.
	reportsDir     = "reports"
	reportsFile    = "pending.json"
	maxReportsFile = 1 << 20
)

// revertReport is one outcome that the hub has not been seen to receive.
type revertReport struct {
	Seq      uint64 `json:"seq"`
	Manager  string `json:"manager"`
	ChangeID string `json:"change_id"`
	Outcome  string `json:"outcome"`
	Error    string `json:"error,omitempty"`
}

func (r revertReport) event() *agentv1.ManagerRevertEvent {
	return &agentv1.ManagerRevertEvent{
		Manager:  r.Manager,
		ChangeId: r.ChangeID,
		Outcome:  r.Outcome,
		Error:    r.Error,
		Seq:      r.Seq,
	}
}

func (r *ManagerRevertRunner) reportsPath() string {
	return filepath.Join(r.dir, reportsDir, reportsFile)
}

// loadReports reads the reports an earlier process left.
func (r *ManagerRevertRunner) loadReports() {
	f, err := os.Open(r.reportsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var reports []revertReport
	if err == nil {
		defer func() { _ = f.Close() }()
		var st fs.FileInfo
		if st, err = f.Stat(); err == nil && st.Size() > maxReportsFile {
			err = fmt.Errorf("the file is %d bytes, more than %d", st.Size(), maxReportsFile)
		} else if err == nil {
			err = json.NewDecoder(f).Decode(&reports)
		}
	}
	if err != nil {
		slog.Error("cannot read the revert reports that waited for the hub", "file", r.reportsPath(), "err", err)
		return
	}
	r.reports = reports[:min(len(reports), maxRevertEventQueue)]
	for _, rep := range r.reports {
		r.seq = max(r.seq, rep.Seq)
	}
}

// saveReports writes the queue atomically; the caller holds r.mu.
func (r *ManagerRevertRunner) saveReports() error {
	if len(r.reports) == 0 {
		if err := os.Remove(r.reportsPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(r.reports)
	if err != nil {
		return err
	}
	dir := filepath.Dir(r.reportsPath())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone already after the rename
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), r.reportsPath()); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// enqueue keeps rep for the hub, on disk. The queue is bounded: when it is
// full the newcomer is dropped (ENG-6); the helper's journal still has it.
func (r *ManagerRevertRunner) enqueue(rep revertReport) {
	r.mu.Lock()
	if len(r.reports) >= maxRevertEventQueue {
		r.mu.Unlock()
		slog.Warn("too many revert reports wait for the hub: the newest is dropped", "manager", rep.Manager, "change_id", rep.ChangeID, "outcome", rep.Outcome)
		return
	}
	r.seq++
	rep.Seq = r.seq
	r.reports = append(r.reports, rep)
	err := r.saveReports()
	r.mu.Unlock()
	if err != nil {
		slog.Error("cannot keep a revert report on disk: a restart would lose it", "manager", rep.Manager, "change_id", rep.ChangeID, "err", err)
	}
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// pendingReports returns the reports the hub has not been seen to receive.
func (r *ManagerRevertRunner) pendingReports() []revertReport {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.reports)
}

// delivered forgets the reports with these sequence numbers.
func (r *ManagerRevertRunner) delivered(seqs []uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reports = slices.DeleteFunc(r.reports, func(rep revertReport) bool { return slices.Contains(seqs, rep.Seq) })
	if err := r.saveReports(); err != nil {
		slog.Error("cannot drop delivered revert reports from disk: the hub will get them again", "err", err)
	}
}

// reportSender sends the pending reports of one session and forgets them when
// the hub acknowledges them (acked=true, #1333) or, against an older hub, when
// the session has outlived them by settle (#1312). The session loop owns it.
type reportSender struct {
	runner *ManagerRevertRunner
	send   func(*agentv1.ManagerRevertEvent) error
	settle time.Duration
	acked  bool
	sent   map[uint64]time.Time
	// due fires when the oldest sent report can be forgotten (acked=false only).
	due <-chan time.Time
}

// flush sends what this session has not sent yet.
func (s *reportSender) flush() error {
	if s.runner == nil {
		return nil
	}
	for _, rep := range s.runner.pendingReports() {
		if _, ok := s.sent[rep.Seq]; ok {
			continue
		}
		if err := s.send(rep.event()); err != nil {
			return err
		}
		if s.sent == nil {
			s.sent = map[uint64]time.Time{}
		}
		s.sent[rep.Seq] = time.Now()
	}
	s.arm()
	return nil
}

// ack forgets the report with seq when the hub has acknowledged it (#1333).
func (s *reportSender) ack(seq uint64) {
	if s.runner == nil || seq == 0 {
		return
	}
	if _, ok := s.sent[seq]; !ok {
		return
	}
	s.runner.delivered([]uint64{seq})
	delete(s.sent, seq)
}

// settled forgets the reports that were sent settle ago or longer.
func (s *reportSender) settled() {
	if s.acked {
		s.due = nil
		return
	}
	var done []uint64
	for seq, at := range s.sent {
		if time.Since(at) >= s.settle {
			done = append(done, seq)
		}
	}
	if len(done) > 0 {
		s.runner.delivered(done)
		for _, seq := range done {
			delete(s.sent, seq)
		}
	}
	s.due = nil
	s.arm()
}

func (s *reportSender) arm() {
	if s.acked || s.due != nil || len(s.sent) == 0 {
		return
	}
	var oldest time.Time
	for _, at := range s.sent {
		if oldest.IsZero() || at.Before(oldest) {
			oldest = at
		}
	}
	s.due = time.After(time.Until(oldest.Add(s.settle)))
}
