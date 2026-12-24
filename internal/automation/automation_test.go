package automation

import (
	"context"
	"errors"
	"testing"

	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func validSample() Definition {
	return Definition{
		Version:   1,
		ID:        "auto-nightly-index",
		Name:      "Index downloads",
		Enabled:   true, // SaveDraft must force this to false
		Node:      "all",
		Trigger:   Trigger{Kind: "schedule.cron", Param: "0 3 * * *"},
		Condition: Condition{Kind: "time_window", From: "08:00", To: "22:00"},
		Requires:  []Requirement{{Node: "node-b", Kind: "app", Name: "file-indexer", WhenOff: "keep"}},
		Actions: []Action{
			{Kind: "app.start", Node: "node-b", Name: "file-indexer"},
			{Kind: "notify", Detail: "Index built"},
		},
	}
}

func TestParseIgnoresUnknownKeys(t *testing.T) {
	raw := []byte(`{
		"version": 1,
		"id": "auto-1",
		"name": "Test",
		"node": "all",
		"future_field": "ignored",
		"trigger": {"kind": "schedule.daily", "param": "04:00", "extra": 123},
		"condition": {"kind": "always"},
		"actions": [{"kind": "notify", "detail": "hello"}]
	}`)
	def, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if errs := Validate(def); len(errs) != 0 {
		t.Fatalf("expected valid definition, got %v", errs)
	}
}

func TestValidateRejectsInvalidDefinitions(t *testing.T) {
	bad := validSample()
	bad.Version = 2
	bad.ID = "BAD ID!"
	bad.Trigger = Trigger{Kind: "schedule.cron", Param: "not-a-cron"}
	bad.Actions = nil
	errs := Validate(bad)
	if len(errs) < 4 {
		t.Fatalf("expected >=4 validation errors, got %d: %v", len(errs), errs)
	}
}

func TestStoreSaveGetListDelete(t *testing.T) {
	ctx := context.Background()
	db := storagetest.Open(t, t.TempDir())
	s := NewStore(db, db)

	rec, err := s.SaveDraft(ctx, "alice", validSample())
	if err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if rec.Definition.Enabled {
		t.Fatal("SaveDraft must force Enabled=false")
	}

	got, err := s.Get(ctx, "auto-nightly-index")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Owner != "alice" || got.Definition.Name != "Index downloads" || got.Definition.Enabled {
		t.Fatalf("unexpected Get result: %+v", got)
	}

	list, err := s.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("List: len=%d err=%v", len(list), err)
	}

	if err := s.Delete(ctx, "auto-nightly-index"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := s.Get(ctx, "auto-nightly-index"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after Delete, got %v", err)
	}
}
