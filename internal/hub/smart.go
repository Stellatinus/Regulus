package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/diskid"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// The S.M.A.R.T. health of the disks (#149, docs/disk-health.md). An agent
// sends a SmartReport after each read of its disks (every 15 minutes, through
// its root helper) and after every connection. The hub keeps:
//
//   - what each server last said about reading its disks (smart_agents), so
//     the page can say why there is no health: no helper, not turned on, no
//     smartctl;
//   - the last reading of each disk (smart_disks), by the identity key of
//     #148, so the history follows a disk that moves;
//   - a history per disk (smart_samples): one sample at most every
//     disk_health_interval, kept for disk_health_retention, thinned to one a
//     day after 90 days.
//
// Everything is written by the writer of seen.go, never on the agent's
// stream. The values are kept as the drive reported them, with the attribute
// each comes from; nothing is converted or predicted here.

const (
	// smartMinGap is the shortest time between two reports of one stream
	// that the hub accepts; the agent sends one every 15 minutes.
	smartMinGap = time.Minute
	// Limits of one report, past those of the agent.
	maxSmartDisks  = 64
	maxSmartValues = 32
	// smartThinAfter is the age after which samples are thinned to one a
	// day.
	smartThinAfter = 90 * 24 * time.Hour
	// smartThinBatch is how many samples one pass of the thinning reads.
	smartThinBatch = 5000
	// Points of a history answer.
	defaultSmartPoints = 500
	maxSmartPoints     = 5000
)

// SmartValueJSON is one value as the drive reported it.
type SmartValueJSON struct {
	Metric     string `json:"metric"`
	Source     string `json:"source"`
	Raw        int64  `json:"raw"`
	Normalized uint32 `json:"normalized,omitempty"`
}

// SmartDiskJSON is the last reading of one disk.
type SmartDiskJSON struct {
	Key       string `json:"key"`
	Device    string `json:"device"`
	Vendor    string `json:"vendor"`
	Model     string `json:"model"`
	Transport string `json:"transport"`
	SizeBytes uint64 `json:"size_bytes"`
	// Status is ok, no_smart, standby or error.
	Status    string           `json:"status"`
	Protocol  string           `json:"protocol"`
	Verdict   string           `json:"verdict"`
	Message   string           `json:"message,omitempty"`
	BlockSize uint32           `json:"block_size,omitempty"`
	Values    []SmartValueJSON `json:"values"`
	ReadAt    time.Time        `json:"read_at"`
	// Current is false for a disk the last report of the server did not
	// have (removed, moved, or read in an earlier state).
	Current bool `json:"current"`
}

// SmartAgentJSON is the answer of GET /api/agents/{id}/smart.
type SmartAgentJSON struct {
	Agent string `json:"agent"`
	// State is the server's: ok, no_helper, not_granted, smartctl_missing,
	// helper_failed, disabled, or not_reported (an agent older than #149, or
	// one that has not reported yet).
	State        string          `json:"state"`
	SmartVersion uint32          `json:"smart_version,omitempty"`
	Message      string          `json:"message,omitempty"`
	ReportedAt   *time.Time      `json:"reported_at,omitempty"`
	Disks        []SmartDiskJSON `json:"disks"`
}

// SmartPointJSON is one sample of a disk's history.
type SmartPointJSON struct {
	At         time.Time         `json:"at"`
	Verdict    string            `json:"verdict,omitempty"`
	BlockSize  uint32            `json:"block_size,omitempty"`
	Values     map[string]int64  `json:"values"`
	Normalized map[string]uint32 `json:"normalized,omitempty"`
}

// SmartHistoryJSON is the answer of GET /api/disks/smart/history.
type SmartHistoryJSON struct {
	Key    string           `json:"key"`
	Agent  string           `json:"agent"`
	Device string           `json:"device"`
	From   time.Time        `json:"from"`
	To     time.Time        `json:"to"`
	Points []SmartPointJSON `json:"points"`
	// Sources names, for each metric, the attribute its values came from in
	// the newest point.
	Sources map[string]string `json:"sources"`
	// Total is how many samples the range holds; Thinned is true when the
	// answer has fewer (the points cap).
	Total           int  `json:"total"`
	Thinned         bool `json:"thinned"`
	IntervalSeconds int  `json:"interval_seconds"`
	RetentionDays   int  `json:"retention_days"`
}

// SmartSource serves the disk health routes. *Hub implements it.
type SmartSource interface {
	AgentSmart(ctx context.Context, agentID string) (SmartAgentJSON, error)
	DiskSmartHistory(ctx context.Context, key string, from, to time.Time, points int) (SmartHistoryJSON, bool, error)
}

// errSmartUnknownDisk is answered for a key the hub has no health of.
var errSmartUnknownDisk = errors.New("no disk health is known for this disk")

// sanitizeSmart bounds a report and cleans its texts. It returns true when it
// cut something.
func sanitizeSmart(r *agentv1.SmartReport) (cut bool) {
	r.State, r.Message = clip(r.GetState(), 32), clip(r.GetMessage(), 300)
	if len(r.Disks) > maxSmartDisks {
		r.Disks, cut = r.Disks[:maxSmartDisks], true
	}
	for _, d := range r.Disks {
		if d.Disk == nil {
			d.Disk = &agentv1.PhysicalDisk{}
		}
		p := d.Disk
		p.Device, p.Vendor, p.Model, p.Serial = cleanText(p.GetDevice()), cleanText(p.GetVendor()), cleanText(p.GetModel()), cleanText(p.GetSerial())
		p.Wwn, p.WwnKind, p.Transport = cleanText(p.GetWwn()), cleanText(p.GetWwnKind()), cleanText(p.GetTransport())
		d.Status, d.Protocol, d.Message = clip(d.GetStatus(), 16), clip(d.GetProtocol(), 16), clip(d.GetMessage(), 300)
		if d.Verdict != "passed" && d.Verdict != "failed" {
			d.Verdict = ""
		}
		if d.GetLogicalBlockSize() > 1<<20 {
			d.LogicalBlockSize = 0
		}
		if len(d.Values) > maxSmartValues {
			d.Values, cut = d.Values[:maxSmartValues], true
		}
		for _, v := range d.Values {
			v.Metric, v.Source = clip(v.GetMetric(), 40), clip(v.GetSource(), 80)
			if v.Normalized > 255 {
				v.Normalized = 0
			}
		}
	}
	return cut
}

// clip cleans s and cuts it to at most n bytes, on a character boundary.
func clip(s string, n int) string {
	s = cleanText(s)
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// smartKeys gives each disk of a report its identity key, as recordDisks
// does: the key of internal/diskid, or a per-server slot key for a disk that
// cannot be identified.
func smartKeys(agentID string, disks []*agentv1.SmartDisk) []string {
	in := make([]diskid.Disk, len(disks))
	for i, d := range disks {
		p := d.GetDisk()
		in[i] = diskid.Disk{
			Device: p.GetDevice(), Vendor: p.GetVendor(), Model: p.GetModel(), Serial: p.GetSerial(),
			WWN: p.GetWwn(), WWNKind: p.GetWwnKind(), Transport: p.GetTransport(), Virtual: p.GetVirtual(),
		}
	}
	ids := diskid.Identify(in)
	keys := make([]string, len(disks))
	for i, id := range ids {
		keys[i] = id.Key
		if keys[i] == "" {
			keys[i] = "slot:" + agentID + ":" + disks[i].GetDisk().GetDevice()
		}
	}
	return keys
}

func smartValues(d *agentv1.SmartDisk) []SmartValueJSON {
	out := make([]SmartValueJSON, 0, len(d.GetValues()))
	for _, v := range d.GetValues() {
		out = append(out, SmartValueJSON{Metric: v.GetMetric(), Source: v.GetSource(), Raw: v.GetRaw(), Normalized: v.GetNormalized()})
	}
	return out
}

// smartInterval and smartRetention are the settings, with the defaults when
// a test built the hub without them.
func (h *Hub) smartInterval() time.Duration {
	if h.cfg.DiskHealthInterval > 0 {
		return h.cfg.DiskHealthInterval
	}
	return time.Hour
}

func (h *Hub) smartRetention() time.Duration {
	if r := h.cfg.DiskHealthRetention.Duration(); r > 0 {
		return r
	}
	return 3650 * 24 * time.Hour
}

// recordSmart stores what an agent reported: its state, the last reading of
// each disk and, when the interval has passed for a disk, a sample of its
// history. at is the hub's time.
func (h *Hub) recordSmart(ctx context.Context, agentID string, rep *agentv1.SmartReport, at time.Time) error {
	now := at.UTC().Unix()
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after a successful commit
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO smart_agents (agent_id, state, smart_version, message, reported_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (agent_id) DO UPDATE SET state = excluded.state, smart_version = excluded.smart_version,
			message = excluded.message, reported_at = excluded.reported_at`,
		agentID, rep.GetState(), int64(rep.GetSmartVersion()), rep.GetMessage(), now); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: at}, "smart_agents", map[string]any{"agent_id": agentID}); err != nil {
		return err
	}
	if rep.GetState() == "ok" {
		interval := h.smartInterval()
		// Readings drift by seconds; a tenth of the interval keeps a sample
		// every interval and not every second one.
		gap := int64((interval - interval/10) / time.Second)
		keys := smartKeys(agentID, rep.GetDisks())
		for i, d := range rep.GetDisks() {
			key := keys[i]
			p := d.GetDisk()
			vals := smartValues(d)
			valuesJSON, _ := json.Marshal(vals)
			var last int64
			err := tx.QueryRowContext(ctx, `SELECT last_sample FROM smart_disks WHERE identity_key = ?`, key).Scan(&last)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			sample := d.GetStatus() == "ok" && len(vals) > 0 && now-last >= gap
			if sample {
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO smart_samples (identity_key, at, agent_id, verdict, block_size, values_json) VALUES (?, ?, ?, ?, ?, ?)
					ON CONFLICT (identity_key, at) DO NOTHING`,
					key, now, agentID, d.GetVerdict(), int64(d.GetLogicalBlockSize()), string(valuesJSON)); err != nil {
					return err
				}
				last = now
			}
			size := p.GetSizeBytes()
			if size > 1<<62 {
				size = 1 << 62
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO smart_disks (identity_key, agent_id, device, vendor, model, transport, size_bytes, status, protocol, verdict, message, block_size, values_json, read_at, last_sample)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (identity_key) DO UPDATE SET agent_id = excluded.agent_id, device = excluded.device,
					vendor = excluded.vendor, model = excluded.model, transport = excluded.transport, size_bytes = excluded.size_bytes,
					status = excluded.status, protocol = excluded.protocol, verdict = excluded.verdict, message = excluded.message,
					block_size = excluded.block_size, values_json = excluded.values_json, read_at = excluded.read_at,
					last_sample = excluded.last_sample`,
				key, agentID, p.GetDevice(), p.GetVendor(), p.GetModel(), p.GetTransport(), int64(size), d.GetStatus(), d.GetProtocol(),
				d.GetVerdict(), d.GetMessage(), int64(d.GetLogicalBlockSize()), string(valuesJSON), now, last); err != nil {
				return err
			}
			if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: at}, "smart_disks", map[string]any{"identity_key": key}); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// AgentSmart is the state of a server and the last reading of each of its
// disks, in the order of their device names.
func (h *Hub) AgentSmart(ctx context.Context, agentID string) (SmartAgentJSON, error) {
	out := SmartAgentJSON{Agent: agentID, State: "not_reported", Disks: []SmartDiskJSON{}}
	var version, reported int64
	err := h.db.QueryRowContext(ctx, `SELECT state, smart_version, message, reported_at FROM smart_agents WHERE agent_id = ?`, agentID).
		Scan(&out.State, &version, &out.Message, &reported)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	at := time.Unix(reported, 0).UTC()
	out.SmartVersion, out.ReportedAt = uint32(version), &at
	rows, err := h.db.QueryContext(ctx, `
		SELECT identity_key, device, vendor, model, transport, size_bytes, status, protocol, verdict, message, block_size, values_json, read_at
		FROM smart_disks WHERE agent_id = ? ORDER BY device, identity_key`, agentID)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var d SmartDiskJSON
		var size, block, read int64
		var vals string
		if err := rows.Scan(&d.Key, &d.Device, &d.Vendor, &d.Model, &d.Transport, &size, &d.Status, &d.Protocol, &d.Verdict, &d.Message, &block, &vals, &read); err != nil {
			return out, err
		}
		d.SizeBytes, d.BlockSize = uint64(size), uint32(block)
		d.ReadAt = time.Unix(read, 0).UTC()
		d.Current = out.State == "ok" && read >= reported
		if err := json.Unmarshal([]byte(vals), &d.Values); err != nil || d.Values == nil {
			d.Values = []SmartValueJSON{}
		}
		out.Disks = append(out.Disks, d)
	}
	return out, rows.Err()
}

// DiskSmartHistory is the history of one disk between from and to, at most
// points samples (evenly picked, the newest always kept). found is false for
// a key the hub has no reading of.
func (h *Hub) DiskSmartHistory(ctx context.Context, key string, from, to time.Time, points int) (SmartHistoryJSON, bool, error) {
	out := SmartHistoryJSON{
		Key: key, From: from.UTC(), To: to.UTC(), Points: []SmartPointJSON{}, Sources: map[string]string{},
		IntervalSeconds: int(h.smartInterval() / time.Second), RetentionDays: int(h.smartRetention() / (24 * time.Hour)),
	}
	err := h.db.QueryRowContext(ctx, `SELECT agent_id, device FROM smart_disks WHERE identity_key = ?`, key).Scan(&out.Agent, &out.Device)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	rows, err := h.db.QueryContext(ctx, `
		SELECT at, verdict, block_size, values_json FROM smart_samples
		WHERE identity_key = ? AND at >= ? AND at <= ? ORDER BY at`, key, from.Unix(), to.Unix())
	if err != nil {
		return out, true, err
	}
	defer func() { _ = rows.Close() }()
	type row struct {
		at      int64
		verdict string
		block   int64
		vals    string
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.at, &r.verdict, &r.block, &r.vals); err != nil {
			return out, true, err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return out, true, err
	}
	out.Total = len(all)
	picked := pickEvenly(len(all), points)
	out.Thinned = len(picked) < len(all)
	for _, i := range picked {
		r := all[i]
		var vals []SmartValueJSON
		_ = json.Unmarshal([]byte(r.vals), &vals)
		p := SmartPointJSON{At: time.Unix(r.at, 0).UTC(), Verdict: r.verdict, BlockSize: uint32(r.block), Values: map[string]int64{}}
		for _, v := range vals {
			p.Values[v.Metric] = v.Raw
			if v.Normalized > 0 {
				if p.Normalized == nil {
					p.Normalized = map[string]uint32{}
				}
				p.Normalized[v.Metric] = v.Normalized
			}
			out.Sources[v.Metric] = v.Source
		}
		out.Points = append(out.Points, p)
	}
	return out, true, nil
}

// pickEvenly returns the indexes of at most limit of n items, evenly spread,
// with the first and the last always in (limit is at least 2).
func pickEvenly(n, limit int) []int {
	idx := make([]int, 0, min(n, limit))
	if n <= limit {
		for i := 0; i < n; i++ {
			idx = append(idx, i)
		}
		return idx
	}
	for k := 0; k < limit; k++ {
		idx = append(idx, k*(n-1)/(limit-1))
	}
	return idx
}

// pruneSmart deletes the samples older than the retention and thins the ones
// older than 90 days to one a day per disk (the newest of each day). Days are
// UTC days, and only whole days are thinned.
func (h *Hub) pruneSmart(ctx context.Context, now time.Time) error {
	cutoff := now.Add(-h.smartRetention()).Unix()
	if _, err := h.db.ExecContext(ctx, `DELETE FROM smart_samples WHERE at < ?`, cutoff); err != nil {
		return err
	}
	const day = 24 * 60 * 60
	thinBefore := now.Add(-smartThinAfter).Unix() / day * day
	for {
		rows, err := h.db.QueryContext(ctx, `
			SELECT identity_key, at FROM smart_samples WHERE at < ? AND daily = 0
			ORDER BY identity_key, at LIMIT ?`, thinBefore, smartThinBatch)
		if err != nil {
			return err
		}
		type sample struct {
			key string
			at  int64
		}
		var batch []sample
		for rows.Next() {
			var s sample
			if err := rows.Scan(&s.key, &s.at); err != nil {
				_ = rows.Close()
				return err
			}
			batch = append(batch, s)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		full := len(batch) == smartThinBatch
		tx, err := h.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		for i := 0; i < len(batch); {
			j := i
			for j < len(batch) && batch[j].key == batch[i].key && batch[j].at/day == batch[i].at/day {
				j++
			}
			if j == len(batch) && full && i > 0 {
				break // the group may go on in the next batch
			}
			for k := i; k < j-1; k++ {
				if _, err := tx.ExecContext(ctx, `DELETE FROM smart_samples WHERE identity_key = ? AND at = ?`, batch[k].key, batch[k].at); err != nil {
					_ = tx.Rollback()
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `UPDATE smart_samples SET daily = 1 WHERE identity_key = ? AND at = ?`, batch[j-1].key, batch[j-1].at); err != nil {
				_ = tx.Rollback()
				return err
			}
			i = j
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if !full {
			return nil
		}
	}
}

// runSmartPrune prunes the disk health history every hour, in the hub that
// holds the lock (startTimers).
func (h *Hub) runSmartPrune(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := h.pruneSmart(ctx, time.Now()); err != nil && ctx.Err() == nil {
				h.log.Warn("pruning the disk health history", "err", err)
			}
		}
	}
}

// smartRoutes serve the disk health. Both need inventory.read (a model and a
// health record identify hardware) and every read is audited, as the epic
// asks (#147).
type smartRoutes struct {
	src   SmartSource
	audit func(r *http.Request, target, detail string, kv ...string)
}

func (sr smartRoutes) agent(w http.ResponseWriter, r *http.Request) {
	if sr.src == nil {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("id")
	body, err := sr.src.AgentSmart(r.Context(), id)
	if err != nil {
		writeInternal(w)
		return
	}
	sr.record(r, id, "server", "")
	w.Header().Set("Cache-Control", "no-store")
	writeJSONBody(w, http.StatusOK, body)
}

func (sr smartRoutes) history(w http.ResponseWriter, r *http.Request) {
	if sr.src == nil {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	key := q.Get("key")
	if key == "" || len(key) > 512 {
		writeJSONErrorCode(w, http.StatusBadRequest, "key must name a disk", codeInvalidRange)
		return
	}
	to := time.Now().UTC()
	from := time.Unix(0, 0).UTC()
	var err error
	if v := q.Get("from"); v != "" {
		if from, err = time.Parse(time.RFC3339, v); err != nil {
			writeJSONErrorCode(w, http.StatusBadRequest, "from must be an RFC 3339 time", codeInvalidRange)
			return
		}
	}
	if v := q.Get("to"); v != "" {
		if to, err = time.Parse(time.RFC3339, v); err != nil {
			writeJSONErrorCode(w, http.StatusBadRequest, "to must be an RFC 3339 time", codeInvalidRange)
			return
		}
	}
	if !from.Before(to) {
		writeJSONErrorCode(w, http.StatusBadRequest, "from must be before to", codeInvalidRange)
		return
	}
	points := defaultSmartPoints
	if v := q.Get("points"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 2 || n > maxSmartPoints {
			writeJSONErrorCode(w, http.StatusBadRequest, "points must be an integer from 2 to 5000", codeInvalidRange)
			return
		}
		points = n
	}
	body, found, err := sr.src.DiskSmartHistory(r.Context(), key, from, to, points)
	if err != nil {
		writeInternal(w)
		return
	}
	if !found {
		writeJSONErrorCode(w, http.StatusNotFound, errSmartUnknownDisk.Error(), codeDiskHealthUnknown)
		return
	}
	// The audit names the server and the device, never the key: a key can
	// hold a serial number.
	sr.record(r, body.Agent, "disk", body.Device)
	w.Header().Set("Cache-Control", "no-store")
	writeJSONBody(w, http.StatusOK, body)
}

func (sr smartRoutes) record(r *http.Request, target, what, device string) {
	if sr.audit == nil {
		return
	}
	detail := "read the disk health of the server"
	if what == "disk" {
		detail = "read the disk health history of " + device
	}
	sr.audit(r, target, detail, "what", what, "device", device)
}

// smartAudit is the audit of the routes, through the auth service.
func smartAudit(a *auth.Service) func(r *http.Request, target, detail string, kv ...string) {
	if a == nil {
		return nil
	}
	return func(r *http.Request, target, detail string, kv ...string) {
		u, _ := auth.UserFrom(r.Context())
		a.RecordCode(r.Context(), u.Username, auth.EventDiskHealthRead, target, detail, auth.CodeDiskHealthRead, kv...)
	}
}
