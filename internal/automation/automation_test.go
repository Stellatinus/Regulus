package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/CodexCircle/Regulus/internal/alerts"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func validSample() Definition {
	return Definition{
		Version:   1,
		ID:        "auto-nightly-index",
		Name:      "Index downloads",
		Enabled:   true, // the store must force this to false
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

	rec, err := s.Create(ctx, "alice", validSample())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if rec.Definition.Enabled {
		t.Fatal("Create must force Enabled=false")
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

type cases struct {
	Cron            struct{ Valid, Invalid []string }
	Time            struct{ Valid, Invalid []string }
	AlertConditions []string
}

func readCases(t *testing.T) cases {
	t.Helper()
	raw, err := os.ReadFile("testdata/v1_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var c cases
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func codes(d Definition) []string {
	var out []string
	for _, e := range Validate(d) {
		out = append(out, e.Code+" "+e.Field)
	}
	return out
}

func TestValidateCronAndTime(t *testing.T) {
	c := readCases(t)
	check := func(trigger string, value string, ok bool) {
		d := validSample()
		d.Trigger = Trigger{Kind: trigger, Param: value}
		if got := len(Validate(d)) == 0; got != ok {
			t.Errorf("%s %q: valid = %v, want %v", trigger, value, got, ok)
		}
	}
	for _, v := range c.Cron.Valid {
		check("schedule.cron", v, true)
	}
	for _, v := range c.Cron.Invalid {
		check("schedule.cron", v, false)
	}
	for _, v := range c.Time.Valid {
		check("schedule.daily", v, true)
	}
	for _, v := range c.Time.Invalid {
		check("schedule.daily", v, false)
		d := validSample()
		d.Condition = Condition{Kind: "time_window", From: v, To: v}
		if len(Validate(d)) != 2 {
			t.Errorf("time_window %q: %v", v, codes(d))
		}
	}
}

func TestEveryAlertConditionIsATrigger(t *testing.T) {
	var all []string
	for _, c := range alerts.Conditions() {
		all = append(all, string(c))
		d := validSample()
		d.Trigger = Trigger{Kind: "alert.opened", Param: string(c)}
		if errs := Validate(d); len(errs) != 0 {
			t.Errorf("%s: %v", c, errs)
		}
	}
	if got := readCases(t).AlertConditions; !slices.Equal(got, all) {
		t.Errorf("testdata alertConditions = %v, internal/alerts has %v", got, all)
	}
}

func TestValidateBoundsAndDefaults(t *testing.T) {
	d := validSample()
	d.Name = strings.Repeat("è", MaxNameLen)
	if errs := Validate(d); len(errs) != 0 {
		t.Errorf("80 runes: %v", errs)
	}
	d.Name += "è"
	if len(Validate(d)) != 1 {
		t.Errorf("81 runes: %v", codes(d))
	}

	long := strings.Repeat("a", 200)
	d = validSample()
	d.Node = long
	d.Requires[0].Node, d.Requires[0].Name = long, long
	d.Actions[0].Node, d.Actions[0].Name = long, long
	if got := len(Validate(d)); got != 5 {
		t.Errorf("long node and name fields: %v", codes(d))
	}

	p, err := Parse([]byte(`{"version":1,"id":"a","name":"n","node":"all","trigger":{"kind":"schedule.daily","param":"03:00"},"requires":[{"node":"local","kind":"app","name":"x"}],"actions":[{"kind":"notify","detail":"d"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if p.Requires[0].WhenOff != "start" || p.Condition.Kind != "always" {
		t.Errorf("defaults: whenOff=%q condition=%q", p.Requires[0].WhenOff, p.Condition.Kind)
	}
}

// big is a definition whose text is full of characters encoding/json escapes
// by default.
func big(detail string) Definition {
	d := validSample()
	d.Actions = nil
	for range MaxActions {
		d.Actions = append(d.Actions, Action{Kind: "notify", Detail: strings.Repeat(detail, MaxDetailLen)})
	}
	return d
}

func TestStoreReadsBackWhatItAccepted(t *testing.T) {
	ctx := context.Background()
	db := storagetest.Open(t, t.TempDir())
	s := NewStore(db, db)
	if _, err := s.Create(ctx, "alice", big("<")); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := s.Get(ctx, "auto-nightly-index"); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if _, err := s.List(ctx); err != nil {
		t.Fatalf("List: %v", err)
	}
	// A control character takes six bytes encoded: over the limit, refused.
	d := big("\x01")
	d.ID = "auto-too-big"
	var ve ValidationError
	if _, err := s.Create(ctx, "alice", d); !errors.As(err, &ve) || ve.Code != "definition_too_large" {
		t.Fatalf("Create over the limit: %v", err)
	}
	// A row that is already larger than what Parse takes is still read.
	raw, _ := json.Marshal(big("<"))
	if len(raw) <= MaxDefinitionBytes {
		t.Fatalf("test row is only %d bytes", len(raw))
	}
	if _, err := db.ExecContext(ctx, `UPDATE automations SET definition = ?`, string(raw)); err != nil {
		t.Fatal(err)
	}
	if list, err := s.List(ctx); err != nil || len(list) != 1 {
		t.Fatalf("List of a large row: %d %v", len(list), err)
	}
}

func TestStoreCreateAndUpdateAreSeparate(t *testing.T) {
	ctx := context.Background()
	db := storagetest.Open(t, t.TempDir())
	s := NewStore(db, db)
	d := validSample()
	if _, _, err := s.Update(ctx, "alice", d); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update of a missing id: %v", err)
	}
	first, err := s.Create(ctx, "alice", d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "bob", d); !errors.Is(err, ErrExists) {
		t.Fatalf("Create of an existing id: %v", err)
	}
	d.Name = "Renamed"
	d.Actions[1].Detail = "other"
	rec, changed, err := s.Update(ctx, "alice", d)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(changed, []string{"name", "actions"}) {
		t.Errorf("changed = %v", changed)
	}
	if !rec.CreatedAt.Equal(first.CreatedAt) {
		t.Errorf("created_at changed")
	}
	if _, changed, err = s.Update(ctx, "bob", d); err != nil || !slices.Equal(changed, []string{"owner"}) {
		t.Errorf("changed = %v, %v", changed, err)
	}
}

func TestStoreHoldsTheCountLimitUnderConcurrency(t *testing.T) {
	ctx := context.Background()
	db := storagetest.Open(t, t.TempDir())
	s := NewStore(db, db)
	create := func(i int) error {
		d := validSample()
		d.ID = fmt.Sprintf("auto-%d", i)
		_, err := s.Create(ctx, "alice", d)
		return err
	}
	for i := range MaxAutomations - 1 {
		if err := create(i); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	errs := make([]error, 16)
	for i := range errs {
		wg.Go(func() { errs[i] = create(1000 + i) })
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !errors.Is(err, ErrTooManyAutomations) {
			t.Error(err)
		}
	}
	if ok != 1 {
		t.Errorf("%d creates passed the last free place", ok)
	}
}
