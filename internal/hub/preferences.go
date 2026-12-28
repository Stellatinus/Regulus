package hub

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// maxPreferencesBytes bounds the preferences JSON a user can store (ENG-6).
const maxPreferencesBytes = 16 << 10

// PreferencesStore keeps per-account dashboard preferences (display, node
// telemetry defaults, Lab options) in the replicated hub database (#1364,
// ARCH-9, NODE-6). *Hub implements it.
type PreferencesStore interface {
	Preferences(ctx context.Context, userID int64) (prefs json.RawMessage, updatedAt time.Time, found bool, err error)
	SetPreferences(ctx context.Context, userID int64, prefs json.RawMessage) error
}

// Preferences implements PreferencesStore.
func (h *Hub) Preferences(ctx context.Context, userID int64) (json.RawMessage, time.Time, bool, error) {
	var raw, updated string
	err := h.store.Read.QueryRowContext(ctx,
		`SELECT preferences, updated_at FROM account_preferences WHERE user_id = ?`, userID).Scan(&raw, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, false, nil
	}
	if err != nil {
		return nil, time.Time{}, false, fmt.Errorf("read preferences: %w", err)
	}
	at, _ := time.Parse(time.RFC3339Nano, updated)
	return json.RawMessage(raw), at, true, nil
}

// SetPreferences implements PreferencesStore.
func (h *Hub) SetPreferences(ctx context.Context, userID int64, prefs json.RawMessage) error {
	now := time.Now()
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("save preferences: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO account_preferences (user_id, preferences, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT (user_id) DO UPDATE SET preferences = excluded.preferences, updated_at = excluded.updated_at`,
		userID, string(prefs), now.UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("save preferences: %w", err)
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "account_preferences", map[string]any{"user_id": userID}); err != nil {
		return fmt.Errorf("save preferences: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("save preferences: %w", err)
	}
	return nil
}

type preferencesJSON struct {
	Preferences json.RawMessage `json:"preferences"`
	UpdatedAt   *time.Time      `json:"updated_at,omitempty"`
}

// preferencesHandlers serves GET and PUT /api/account/preferences.
type preferencesHandlers struct {
	prefs PreferencesStore
	log   *slog.Logger
}

func (h preferencesHandlers) get(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFrom(r.Context())
	if !ok || h.prefs == nil {
		writeJSONError(w, http.StatusNotFound, "preferences are not available")
		return
	}
	prefs, at, found, err := h.prefs.Preferences(r.Context(), user.ID)
	if err != nil {
		h.log.Error("reading account preferences failed", "err", err)
		writeInternal(w)
		return
	}
	out := preferencesJSON{Preferences: json.RawMessage("null")}
	if found {
		out.Preferences, out.UpdatedAt = prefs, &at
	}
	writeJSONBody(w, http.StatusOK, out)
}

func (h preferencesHandlers) put(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFrom(r.Context())
	if !ok || h.prefs == nil {
		writeJSONError(w, http.StatusNotFound, "preferences are not available")
		return
	}
	var body struct {
		Preferences json.RawMessage `json:"preferences"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPreferencesBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "preferences payload is too large")
			return
		}
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid JSON body", codeInvalidJSON)
		return
	}
	trimmed := bytes.TrimSpace(body.Preferences)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		writeJSONError(w, http.StatusBadRequest, `"preferences" must be a JSON object`)
		return
	}
	if err := h.prefs.SetPreferences(r.Context(), user.ID, trimmed); err != nil {
		h.log.Error("saving account preferences failed", "err", err)
		writeInternal(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
