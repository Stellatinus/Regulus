package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// The database check made from the dashboard (#884, docs/database.md): POST
// /api/database/check runs the checks of `regulus db check` now, with the
// settings this hub runs on, and answers each as a line with a result. It is
// not GET /api/database, which is the last background check's one boolean and
// is public; this one needs settings.view and connects to the database.

const (
	codeDatabaseCheckBusy        = "database_check_busy"
	codeDatabaseCheckUnavailable = "database_check_unavailable"
)

// dbCheckTimeout bounds one check: a PostgreSQL that does not answer must not
// hold the request (and the one slot) for longer than the driver's own
// connection timeout allows for.
const dbCheckTimeout = 20 * time.Second

// DatabaseCheck runs the checks of `regulus db check` against the database this
// hub is configured for. The hub implements it; a test can fake it.
type DatabaseCheck interface {
	// CheckDatabase answers at once with busy when another check is running.
	CheckDatabase(ctx context.Context) (insp storage.Inspection, busy bool)
}

// CheckDatabase is storage.Inspect for this hub's settings, one at a time: the
// check connects and takes the migration lock, so a second request while one
// runs is told to try again instead of piling up connections.
func (h *Hub) CheckDatabase(ctx context.Context) (storage.Inspection, bool) {
	if !h.dbChecking.CompareAndSwap(false, true) {
		return storage.Inspection{}, true
	}
	defer h.dbChecking.Store(false)
	return storage.Inspect(ctx, h.cfg.Storage()), false
}

type dbCheckHandlers struct {
	check DatabaseCheck
}

// run is POST /api/database/check.
func (d dbCheckHandlers) run(w http.ResponseWriter, r *http.Request) {
	if d.check == nil {
		writeJSONErrorCode(w, http.StatusNotFound, "the database check is not available", codeDatabaseCheckUnavailable)
		return
	}
	var body struct{}
	if !decodeBody(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbCheckTimeout)
	defer cancel()
	insp, busy := d.check.CheckDatabase(ctx)
	if busy {
		w.Header().Set("Retry-After", "5")
		writeJSONErrorCode(w, http.StatusConflict, "a database check is already running: try again in a moment", codeDatabaseCheckBusy)
		return
	}
	// The answer holds the time of the check, so the page can say it is fresh.
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(struct {
		storage.Inspection
		CheckedAt time.Time `json:"checked_at"`
	}{insp, time.Now().UTC()})
}
