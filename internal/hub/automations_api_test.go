package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CodexCircle/Regulus/internal/automation"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func TestAutomationsAPI(t *testing.T) {
	db := storagetest.Open(t, t.TempDir())
	store := automation.NewStore(db, db)
	h := NewHandler(Deps{Automations: store})

	// POST /api/automations with invalid payload returns 400 with code.
	req := httptest.NewRequest(http.MethodPost, "/api/automations", bytes.NewBufferString(`{"version":2}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid definition, got %d: %s", rec.Code, rec.Body.String())
	}

	// POST /api/automations with valid payload saves draft (enabled=false).
	valid := `{"version":1,"id":"auto-1","name":"Nightly notify","enabled":true,"node":"all","trigger":{"kind":"schedule.daily","param":"03:00"},"condition":{"kind":"always"},"actions":[{"kind":"notify","detail":"hi"}]}`
	req = httptest.NewRequest(http.MethodPost, "/api/automations", bytes.NewBufferString(valid))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/automations = %d: %s", rec.Code, rec.Body.String())
	}
	var saved automation.Record
	if err := json.NewDecoder(rec.Body).Decode(&saved); err != nil {
		t.Fatalf("decode saved: %v", err)
	}
	if saved.Definition.Enabled {
		t.Fatal("POST /api/automations must force enabled=false")
	}

	// GET /api/automations lists the saved draft.
	req = httptest.NewRequest(http.MethodGet, "/api/automations", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/automations = %d", rec.Code)
	}
	var listResp struct {
		Automations []automation.Record `json:"automations"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&listResp); err != nil || len(listResp.Automations) != 1 {
		t.Fatalf("unexpected list response: %+v err=%v", listResp, err)
	}

	// DELETE /api/automations/{id} removes it.
	req = httptest.NewRequest(http.MethodDelete, "/api/automations/auto-1", nil)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/automations/auto-1 = %d", rec.Code)
	}
	if _, err := store.Get(context.Background(), "auto-1"); err == nil {
		t.Fatal("expected automation deleted")
	}
}
