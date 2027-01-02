package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// Lifecycle statuses of a disk (#150). "not_seen" is recorded automatically
// when a server stops reporting an identifiable disk; "retired" and "failed"
// are set by an administrator.
const (
	DiskStatusActive  = "active"
	DiskStatusNotSeen = "not_seen"
	DiskStatusRetired = "retired"
	DiskStatusFailed  = "failed"
)

// DiskPartition is one reported mount/service space slice on a disk (#1469).
type DiskPartition struct {
	Label      string `json:"label"`
	MountPoint string `json:"mount_point,omitempty"`
	FsType     string `json:"fs_type,omitempty"`
	UsedBytes  uint64 `json:"used_bytes"`
}

// DiskLifecycleRecord is one disk in the hub-wide Disks page (#150).
type DiskLifecycleRecord struct {
	DiskRecord
	Status       string           `json:"status"`
	PurchaseDate string           `json:"purchase_date,omitempty"`
	PriceCents   int64            `json:"price_cents,omitempty"`
	Currency     string           `json:"currency,omitempty"`
	WarrantyEnd  string           `json:"warranty_end,omitempty"`
	Notes        string           `json:"notes,omitempty"`
	RetiredAt    string           `json:"retired_at,omitempty"`
	UpdatedAt    string           `json:"updated_at,omitempty"`
	UpdatedBy    string           `json:"updated_by,omitempty"`
	PowerOnHours *int64           `json:"power_on_hours,omitempty"`
	AgeDays      float64          `json:"age_days"`
	SmartStatus  string           `json:"smart_status,omitempty"`
	SmartVerdict string           `json:"smart_verdict,omitempty"`
	SmartMessage string           `json:"smart_message,omitempty"`
	SmartTempC   *int64           `json:"smart_temp_c,omitempty"`
	SmartValues  []SmartValueJSON `json:"smart_values,omitempty"`
	Partitions   []DiskPartition  `json:"partitions,omitempty"`
}

// DiskEvent is one entry in a disk's lifecycle log (#150).
type DiskEvent struct {
	ID        int64     `json:"id"`
	At        time.Time `json:"at"`
	Key       string    `json:"key"`
	Event     string    `json:"event"`
	AgentID   string    `json:"agent_id,omitempty"`
	FromAgent string    `json:"from_agent,omitempty"`
	ToAgent   string    `json:"to_agent,omitempty"`
	Actor     string    `json:"actor,omitempty"`
	Note      string    `json:"note,omitempty"`
}

// DiskReports holds plain calculations and estimates for the hub-wide Disks page (#150).
type DiskReports struct {
	TotalDisks           int     `json:"total_disks"`
	ActiveDisks          int     `json:"active_disks"`
	NotSeenDisks         int     `json:"not_seen_disks"`
	RetiredDisks         int     `json:"retired_disks"`
	FailedDisks          int     `json:"failed_disks"`
	AvgLifetimeDays      float64 `json:"avg_lifetime_days"`
	ReplacementRateYear  float64 `json:"replacement_rate_per_year"`
	ProjectedReplaceYear float64 `json:"projected_replacements_next_year"`
	TotalSpentCents      int64   `json:"total_spent_cents"`
	PricedDisks          int     `json:"priced_disks"`
	AvgPriceCents        int64   `json:"avg_price_cents"`
	ProjectedCostCents   int64   `json:"projected_cost_next_year_cents"`
	Currency             string  `json:"currency"`
	IsEstimate           bool    `json:"is_estimate"`
}

// DisksLifecycleJSON is the response of GET /api/disks.
type DisksLifecycleJSON struct {
	Disks   []DiskLifecycleRecord `json:"disks"`
	Reports DiskReports           `json:"reports"`
}

// DiskLifecycleUpdate is the body of PATCH /api/disks/{key}.
type DiskLifecycleUpdate struct {
	Status       *string `json:"status,omitempty"`
	PurchaseDate *string `json:"purchase_date,omitempty"`
	PriceCents   *int64  `json:"price_cents,omitempty"`
	Currency     *string `json:"currency,omitempty"`
	WarrantyEnd  *string `json:"warranty_end,omitempty"`
	Notes        *string `json:"notes,omitempty"`
	Note         string  `json:"note,omitempty"`
}

// DiskLifecycleSource serves the hub-wide Disks page and lifecycle log (#150).
type DiskLifecycleSource interface {
	AllDisks(ctx context.Context) (DisksLifecycleJSON, error)
	DiskEvents(ctx context.Context, key string) ([]DiskEvent, error)
	UpdateDiskLifecycle(ctx context.Context, key, actor string, upd DiskLifecycleUpdate) error
	RequestSmartScan(ctx context.Context, key, actor string) (string, error)
}

// AllDisks lists every disk ever seen on the hub, with its lifecycle metadata,
// latest power-on hours (if available), and replacement/cost estimates.
func (h *Hub) AllDisks(ctx context.Context) (DisksLifecycleJSON, error) {
	rows, err := h.db.QueryContext(ctx, `
		SELECT d.identity_key, d.kind, d.identifiable, d.conflict, d.reason, d.agent_id, d.device,
		       d.vendor, d.model, d.serial, d.wwn, d.transport, d.size_bytes, d.is_virtual, d.present,
		       d.first_seen, d.last_seen, d.contested_by,
		       COALESCE(m.status, ''), COALESCE(m.purchase_date, ''), COALESCE(m.price_cents, 0),
		       COALESCE(m.currency, 'EUR'), COALESCE(m.warranty_end, ''), COALESCE(m.notes, ''),
		       COALESCE(m.retired_at, ''), COALESCE(m.updated_at, ''), COALESCE(m.updated_by, ''),
		       COALESCE(s.status, ''), COALESCE(s.verdict, ''), COALESCE(s.message, ''), COALESCE(s.values_json, '')
		FROM disks d
		LEFT JOIN disk_metadata m ON m.identity_key = d.identity_key
		LEFT JOIN smart_disks s ON s.identity_key = d.identity_key
		ORDER BY d.present DESC, d.last_seen DESC, d.identity_key`)
	if err != nil {
		return DisksLifecycleJSON{}, err
	}
	defer func() { _ = rows.Close() }()

	now := time.Now().UTC()
	out := []DiskLifecycleRecord{}
	for rows.Next() {
		var r DiskLifecycleRecord
		var ident, conflict, virtual, present, size int64
		var first, last, valuesJSON string
		if err := rows.Scan(
			&r.Key, &r.Kind, &ident, &conflict, &r.Reason, &r.Agent, &r.Device,
			&r.Vendor, &r.Model, &r.Serial, &r.WWN, &r.Transport, &size, &virtual, &present,
			&first, &last, &r.ContestedBy,
			&r.Status, &r.PurchaseDate, &r.PriceCents, &r.Currency, &r.WarrantyEnd, &r.Notes,
			&r.RetiredAt, &r.UpdatedAt, &r.UpdatedBy,
			&r.SmartStatus, &r.SmartVerdict, &r.SmartMessage, &valuesJSON,
		); err != nil {
			return DisksLifecycleJSON{}, err
		}
		r.Contested = r.ContestedBy != "" && h.agents != nil && h.agents.connected(r.Agent) && h.agents.connected(r.ContestedBy)
		if !r.Contested {
			r.ContestedBy = ""
		}
		r.Identifiable, r.Conflict, r.Virtual, r.Present = ident == 1, conflict == 1, virtual == 1, present == 1
		r.SizeBytes = uint64(size)
		r.FirstSeen, _ = time.Parse(time.RFC3339, first)
		r.LastSeen, _ = time.Parse(time.RFC3339, last)
		if r.Status == "" {
			if r.Present {
				r.Status = DiskStatusActive
			} else {
				r.Status = DiskStatusNotSeen
			}
		}
		if r.Currency == "" {
			r.Currency = "EUR"
		}
		if hours, temp, vals := parseSmartSummary(valuesJSON); len(vals) > 0 {
			r.PowerOnHours = hours
			r.SmartTempC = temp
			r.SmartValues = vals
		}
		r.AgeDays = diskAgeDays(r.PurchaseDate, r.FirstSeen, r.RetiredAt, r.Status, now)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return DisksLifecycleJSON{}, err
	}
	partsByKey := h.diskPartitionsMap(ctx)
	for i := range out {
		if ps := partsByKey[out[i].Key]; len(ps) > 0 {
			out[i].Partitions = ps
		}
	}
	return DisksLifecycleJSON{Disks: out, Reports: computeDiskReports(out, now)}, nil
}

func (h *Hub) diskPartitionsMap(ctx context.Context) map[string][]DiskPartition {
	out := map[string][]DiskPartition{}
	rows, err := h.db.QueryContext(ctx, `
		SELECT disk_key, unit, mount_point, fs_type, bytes
		FROM service_disk_space
		WHERE disk_key != '' AND bytes > 0
		ORDER BY bytes DESC, unit`)
	if err != nil {
		return out
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var key, unit, mp, fs string
		var b int64
		if err := rows.Scan(&key, &unit, &mp, &fs, &b); err != nil {
			continue
		}
		if len(out[key]) >= 16 { // ENG-6
			continue
		}
		label := unit
		if label == "" {
			label = mp
		}
		out[key] = append(out[key], DiskPartition{
			Label:      label,
			MountPoint: mp,
			FsType:     fs,
			UsedBytes:  uint64(max(0, b)),
		})
	}
	return out
}

func parseSmartSummary(valuesJSON string) (hours *int64, temp *int64, vals []SmartValueJSON) {
	if valuesJSON == "" {
		return nil, nil, nil
	}
	if err := json.Unmarshal([]byte(valuesJSON), &vals); err != nil {
		return nil, nil, nil
	}
	for _, v := range vals {
		switch v.Metric {
		case "power_on_hours":
			h := v.Raw
			hours = &h
		case "temperature_celsius":
			t := v.Raw
			temp = &t
		}
	}
	return hours, temp, vals
}

func diskAgeDays(purchaseDate string, firstSeen time.Time, retiredAt, status string, now time.Time) float64 {
	start := firstSeen
	if purchaseDate != "" {
		if t, err := time.Parse("2006-01-02", purchaseDate); err == nil {
			start = t
		}
	}
	if start.IsZero() {
		return 0
	}
	end := now
	if (status == DiskStatusRetired || status == DiskStatusFailed) && retiredAt != "" {
		if t, err := time.Parse(time.RFC3339, retiredAt); err == nil {
			end = t
		}
	}
	d := end.Sub(start).Hours() / 24
	if d < 0 {
		return 0
	}
	return math.Round(d*10) / 10
}

func computeDiskReports(disks []DiskLifecycleRecord, now time.Time) DiskReports {
	rep := DiskReports{TotalDisks: len(disks), Currency: "EUR", IsEstimate: true}
	var retiredDaysSum float64
	var retiredCount int
	var earliest time.Time

	for _, d := range disks {
		if !d.FirstSeen.IsZero() && (earliest.IsZero() || d.FirstSeen.Before(earliest)) {
			earliest = d.FirstSeen
		}
		switch d.Status {
		case DiskStatusActive:
			rep.ActiveDisks++
		case DiskStatusNotSeen:
			rep.NotSeenDisks++
		case DiskStatusRetired:
			rep.RetiredDisks++
			retiredDaysSum += d.AgeDays
			retiredCount++
		case DiskStatusFailed:
			rep.FailedDisks++
			retiredDaysSum += d.AgeDays
			retiredCount++
		}
		if d.PriceCents > 0 {
			rep.TotalSpentCents += d.PriceCents
			rep.PricedDisks++
			if d.Currency != "" {
				rep.Currency = d.Currency
			}
		}
	}
	if retiredCount > 0 {
		rep.AvgLifetimeDays = math.Round((retiredDaysSum/float64(retiredCount))*10) / 10
	}
	if !earliest.IsZero() && retiredCount > 0 {
		spanYears := now.Sub(earliest).Hours() / (24 * 365.25)
		if spanYears < 1.0/12.0 {
			spanYears = 1.0 / 12.0
		}
		rep.ReplacementRateYear = math.Round((float64(retiredCount)/spanYears)*100) / 100
	}
	if rep.AvgLifetimeDays > 0 && rep.ActiveDisks > 0 {
		rep.ProjectedReplaceYear = math.Round((float64(rep.ActiveDisks)*(365.25/rep.AvgLifetimeDays))*100) / 100
	} else {
		rep.ProjectedReplaceYear = rep.ReplacementRateYear
	}
	if rep.PricedDisks > 0 {
		rep.AvgPriceCents = rep.TotalSpentCents / int64(rep.PricedDisks)
		rep.ProjectedCostCents = int64(math.Round(rep.ProjectedReplaceYear * float64(rep.AvgPriceCents)))
	}
	return rep
}

// DiskEvents lists the lifecycle events of one disk, newest first.
func (h *Hub) DiskEvents(ctx context.Context, key string) ([]DiskEvent, error) {
	rows, err := h.db.QueryContext(ctx, `
		SELECT id, at, identity_key, event, agent_id, from_agent, to_agent, actor, note
		FROM disk_events
		WHERE identity_key = ?
		ORDER BY id DESC LIMIT 500`, key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []DiskEvent{}
	for rows.Next() {
		var ev DiskEvent
		var at string
		if err := rows.Scan(&ev.ID, &at, &ev.Key, &ev.Event, &ev.AgentID, &ev.FromAgent, &ev.ToAgent, &ev.Actor, &ev.Note); err != nil {
			return nil, err
		}
		ev.At, _ = time.Parse(time.RFC3339, at)
		out = append(out, ev)
	}
	return out, rows.Err()
}

var errUnknownDisk = errors.New("unknown disk")
var errInvalidDiskLifecycle = errors.New("invalid disk lifecycle update")

// UpdateDiskLifecycle updates metadata/status for a disk and logs an event.
func (h *Hub) UpdateDiskLifecycle(ctx context.Context, key, actor string, upd DiskLifecycleUpdate) error {
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var present int
	if err := tx.QueryRowContext(ctx, `SELECT present FROM disks WHERE identity_key = ?`, key).Scan(&present); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errUnknownDisk
		}
		return err
	}

	curStatus := DiskStatusActive
	if present == 0 {
		curStatus = DiskStatusNotSeen
	}
	var purchaseDate, currency, warrantyEnd, notes, retiredAt string
	var priceCents int64
	err = tx.QueryRowContext(ctx, `
		SELECT status, purchase_date, price_cents, currency, warranty_end, notes, retired_at
		FROM disk_metadata WHERE identity_key = ?`, key).Scan(
		&curStatus, &purchaseDate, &priceCents, &currency, &warrantyEnd, &notes, &retiredAt,
	)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if currency == "" {
		currency = "EUR"
	}

	prevStatus := curStatus
	if upd.Status != nil {
		s := strings.TrimSpace(*upd.Status)
		switch s {
		case DiskStatusActive, DiskStatusNotSeen, DiskStatusRetired, DiskStatusFailed:
			curStatus = s
			if (s == DiskStatusRetired || s == DiskStatusFailed) && retiredAt == "" {
				retiredAt = now
			} else if s == DiskStatusActive {
				retiredAt = ""
			}
		default:
			return errInvalidDiskLifecycle
		}
	}
	if upd.PurchaseDate != nil {
		d := strings.TrimSpace(*upd.PurchaseDate)
		if d != "" {
			if _, err := time.Parse("2006-01-02", d); err != nil {
				return errInvalidDiskLifecycle
			}
		}
		purchaseDate = d
	}
	if upd.PriceCents != nil {
		if *upd.PriceCents < 0 {
			return errInvalidDiskLifecycle
		}
		priceCents = *upd.PriceCents
	}
	if upd.Currency != nil {
		c := strings.ToUpper(strings.TrimSpace(*upd.Currency))
		if len(c) > 8 {
			return errInvalidDiskLifecycle
		}
		if c != "" {
			currency = c
		}
	}
	if upd.WarrantyEnd != nil {
		d := strings.TrimSpace(*upd.WarrantyEnd)
		if d != "" {
			if _, err := time.Parse("2006-01-02", d); err != nil {
				return errInvalidDiskLifecycle
			}
		}
		warrantyEnd = d
	}
	if upd.Notes != nil {
		notes = strings.TrimSpace(*upd.Notes)
		if len(notes) > 2000 {
			notes = notes[:2000]
		}
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO disk_metadata (identity_key, status, purchase_date, price_cents, currency, warranty_end, notes, retired_at, updated_at, updated_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (identity_key) DO UPDATE SET
			status = excluded.status, purchase_date = excluded.purchase_date,
			price_cents = excluded.price_cents, currency = excluded.currency,
			warranty_end = excluded.warranty_end, notes = excluded.notes,
			retired_at = excluded.retired_at, updated_at = excluded.updated_at,
			updated_by = excluded.updated_by`,
		key, curStatus, purchaseDate, priceCents, currency, warrantyEnd, notes, retiredAt, now, actor); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{}, "disk_metadata", map[string]any{"identity_key": key}); err != nil {
		return err
	}

	evType := "metadata_updated"
	if curStatus != prevStatus {
		evType = curStatus
	}
	var eventID int64
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO disk_events (at, identity_key, event, actor, note)
		VALUES (?, ?, ?, ?, ?) RETURNING id`,
		now, key, evType, actor, strings.TrimSpace(upd.Note)).Scan(&eventID); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{}, "disk_events", map[string]any{"id": eventID}); err != nil {
		return err
	}
	return tx.Commit()
}

type diskLifecycleRoutes struct {
	src   DiskLifecycleSource
	audit *auth.Service
}

func (dl diskLifecycleRoutes) list(w http.ResponseWriter, r *http.Request) {
	if dl.src == nil {
		http.NotFound(w, r)
		return
	}
	body, err := dl.src.AllDisks(r.Context())
	if err != nil {
		writeInternal(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSONBody(w, http.StatusOK, body)
}

func (dl diskLifecycleRoutes) events(w http.ResponseWriter, r *http.Request) {
	if dl.src == nil {
		http.NotFound(w, r)
		return
	}
	key, err := url.PathUnescape(r.PathValue("key"))
	if err != nil || key == "" {
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid disk key", codeInvalidRange)
		return
	}
	evs, err := dl.src.DiskEvents(r.Context(), key)
	if err != nil {
		writeInternal(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSONBody(w, http.StatusOK, map[string]any{"key": key, "events": evs})
}

func (dl diskLifecycleRoutes) update(w http.ResponseWriter, r *http.Request) {
	if dl.src == nil {
		http.NotFound(w, r)
		return
	}
	key, err := url.PathUnescape(r.PathValue("key"))
	if err != nil || key == "" {
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid disk key", codeInvalidRange)
		return
	}
	var upd DiskLifecycleUpdate
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&upd); err != nil {
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid JSON", codeInvalidRange)
		return
	}
	actor := ""
	if u, ok := auth.UserFrom(r.Context()); ok {
		actor = u.Username
	}
	err = dl.src.UpdateDiskLifecycle(r.Context(), key, actor, upd)
	switch {
	case errors.Is(err, errUnknownDisk):
		writeJSONErrorCode(w, http.StatusNotFound, "unknown disk", codeDiskHealthUnknown)
		return
	case errors.Is(err, errInvalidDiskLifecycle):
		writeJSONErrorCode(w, http.StatusBadRequest, err.Error(), codeInvalidRange)
		return
	case err != nil:
		writeInternal(w)
		return
	}
	if dl.audit != nil {
		dl.audit.RecordCode(r.Context(), actor, auth.EventDiskLifecycleEdit, key, "updated disk lifecycle", auth.EventDiskLifecycleEdit)
	}
	writeJSONBody(w, http.StatusOK, map[string]bool{"ok": true})
}

var errDiskNodeOffline = errors.New("owning node is offline")

// RequestSmartScan records an on-demand S.M.A.R.T. analysis request for a disk
// whose owning node is online (#1469).
func (h *Hub) RequestSmartScan(ctx context.Context, key, actor string) (string, error) {
	var agentID string
	err := h.db.QueryRowContext(ctx, `SELECT agent_id FROM disks WHERE identity_key = ?`, key).Scan(&agentID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errUnknownDisk
	}
	if err != nil {
		return "", err
	}
	if h.agents == nil || !h.agents.connected(agentID) {
		return "", errDiskNodeOffline
	}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC().Format(time.RFC3339)
	var eventID int64
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO disk_events (at, identity_key, event, agent_id, actor, note)
		VALUES (?, ?, 'smart_scan_requested', ?, ?, '') RETURNING id`,
		now, key, agentID, actor).Scan(&eventID); err != nil {
		return "", err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{}, "disk_events", map[string]any{"id": eventID}); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return agentID, nil
}

func (dl diskLifecycleRoutes) smartScan(w http.ResponseWriter, r *http.Request) {
	if dl.src == nil {
		http.NotFound(w, r)
		return
	}
	key, err := url.PathUnescape(r.PathValue("key"))
	if err != nil || key == "" {
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid disk key", codeInvalidRange)
		return
	}
	actor := ""
	if u, ok := auth.UserFrom(r.Context()); ok {
		actor = u.Username
	}
	agentID, err := dl.src.RequestSmartScan(r.Context(), key, actor)
	switch {
	case errors.Is(err, errUnknownDisk):
		writeJSONErrorCode(w, http.StatusNotFound, "unknown disk", codeDiskHealthUnknown)
		return
	case errors.Is(err, errDiskNodeOffline):
		writeJSONErrorCode(w, http.StatusConflict, "owning node is offline", "node_offline")
		return
	case err != nil:
		writeInternal(w)
		return
	}
	if dl.audit != nil {
		dl.audit.RecordCode(r.Context(), actor, auth.EventDiskLifecycleEdit, key, "requested SMART analysis", auth.EventDiskLifecycleEdit)
	}
	writeJSONBody(w, http.StatusOK, map[string]any{"ok": true, "status": "scheduled", "agent": agentID})
}
