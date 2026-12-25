package apps

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/storage"
)

func TestAnswerStoreExportAndApplyProfile(t *testing.T) {
	db, err := storage.OpenSQLite(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	v1Specs := []SettingSpec{
		{ID: "base_url", Type: "string", Default: "http://localhost", Validate: &SettingValidate{Pattern: `^https?://`}},
		{ID: "behind_proxy", Type: "bool", Default: false},
		{ID: "data_dir", Type: "path"},
		{ID: "http_port", Type: "number", Target: &SettingTarget{Port: &SettingPort{Service: "ntfy", Container: 80}}},
		{ID: "provider_key", Type: "secret", Secret: SecretTyped},
		{ID: "removed_opt", Type: "string"},
	}

	store := NewAnswerStore(db)
	answers := map[string]any{
		"base_url":     "https://ntfy.example.org",
		"behind_proxy": true,
		"data_dir":     "/srv/ntfy",
		"http_port":    8085,
		"provider_key": "super-secret-should-never-export",
	}
	if err := store.Save(context.Background(), "node-1", "ntfy", "0.1.0", answers, v1Specs); err != nil {
		t.Fatal(err)
	}

	ver, loaded, secs, ok, err := store.Load(context.Background(), "node-1", "ntfy")
	if err != nil || !ok || ver != "0.1.0" || len(secs) != 1 || loaded["base_url"] != "https://ntfy.example.org" {
		t.Fatalf("load = ver=%q ok=%v secs=%v err=%v", ver, ok, secs, err)
	}

	// The value of a secret is neither stored nor replicated (SEC-6).
	if _, has := loaded["provider_key"]; has {
		t.Fatal("secret value was stored")
	}
	var row string
	if err := db.QueryRow(`SELECT answers_json || secret_ids FROM app_install_answers`).Scan(&row); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row, "super-secret") {
		t.Fatal("secret value found in the database row")
	}
	// Unknown ids and invalid values store nothing.
	for _, bad := range []map[string]any{{"nope": "x"}, {"behind_proxy": "yes"}} {
		if err := store.Save(context.Background(), "node-2", "ntfy", "0.1.0", bad, v1Specs); err == nil {
			t.Fatalf("saved %v", bad)
		}
	}

	// An export drops what the specs do not describe, even without specs.
	if got := ExportProfile("ntfy", ver, map[string]any{"provider_key": "v", "other": "v"}, secs, nil); len(got.Answers) != 0 {
		t.Fatalf("unknown ids were exported: %v", got.Answers)
	}

	prof := ExportProfile("ntfy", ver, loaded, secs, v1Specs)
	if prof.Format != 1 || prof.App != "ntfy" {
		t.Fatalf("unexpected profile header: %+v", prof)
	}
	if _, hasSecret := prof.Answers["provider_key"]; hasSecret {
		t.Fatal("secret value must never be exported in profile")
	}
	if _, hasPath := prof.Answers["data_dir"]; hasPath {
		t.Fatal("host path must never be exported in profile")
	}
	if _, hasPort := prof.Answers["http_port"]; hasPort {
		t.Fatal("assigned port must never be exported in profile")
	}
	if len(prof.SecretsToType) != 1 || prof.SecretsToType[0] != "provider_key" {
		t.Fatalf("expected secrets_to_type=[provider_key], got %v", prof.SecretsToType)
	}

	// Round-trip via JSON and YAML.
	rawJSON, err := json.Marshal(prof)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseProfile(rawJSON)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Answers["removed_opt"] = "legacy"
	parsed.Answers["bad_url"] = "not-a-url"

	// Target version 0.2.0 changes default of behind_proxy, drops removed_opt, and adds new_required.
	v2Specs := []SettingSpec{
		{ID: "base_url", Type: "string", Default: "http://localhost", Validate: &SettingValidate{Pattern: `^https?://`}},
		{ID: "behind_proxy", Type: "bool", Default: true},
		{ID: "bad_url", Type: "string", Validate: &SettingValidate{Pattern: `^https?://`}},
		{ID: "provider_key", Type: "secret", Secret: SecretTyped},
		{ID: "new_required", Type: "string", Required: true},
	}

	plan, err := ApplyProfile(parsed, "ntfy", "0.2.0", v2Specs, v1Specs)
	if err != nil {
		t.Fatal(err)
	}
	if plan.ResolvedAnswers["base_url"] != "https://ntfy.example.org" {
		t.Fatalf("expected base_url resolved, got %+v", plan.ResolvedAnswers)
	}
	if len(plan.IgnoredIDs) != 1 || plan.IgnoredIDs[0] != "removed_opt" {
		t.Fatalf("expected removed_opt ignored, got %v", plan.IgnoredIDs)
	}
	if len(plan.AskAgainIDs) != 1 || plan.AskAgainIDs[0] != "bad_url" {
		t.Fatalf("expected bad_url asked again, got %v", plan.AskAgainIDs)
	}
	if len(plan.MissingRequiredIDs) != 1 || plan.MissingRequiredIDs[0] != "new_required" {
		t.Fatalf("expected new_required missing, got %v", plan.MissingRequiredIDs)
	}
	if len(plan.SecretsToType) != 1 || plan.SecretsToType[0] != "provider_key" {
		t.Fatalf("expected provider_key in secrets_to_type, got %v", plan.SecretsToType)
	}
	if len(plan.ChangedDefaults) != 1 || plan.ChangedDefaults[0].SettingID != "behind_proxy" {
		t.Fatalf("expected behind_proxy default change diff, got %+v", plan.ChangedDefaults)
	}
}

func TestSettingSpecReadsTheIndexAndValidates(t *testing.T) {
	var specs []SettingSpec
	raw := `[{"id":"n","type":"number","default":5,"validate":{"min":1,"max":10},"label":{"en":"N"}},
		{"id":"c","type":"choice","choices":[{"value":"a","label":{"en":"A"}}]},
		{"id":"s","type":"string","validate":{"max_length":2}},
		{"id":"g","type":"secret","secret":"generated"},
		{"id":"o","type":"secret","secret":"optional"}]`
	if err := json.Unmarshal([]byte(raw), &specs); err != nil {
		t.Fatal(err)
	}
	p, err := ParseProfile([]byte("regulus_app_profile: 1\napp: x\nanswers: {n: 11, c: b, s: abc, g: v}\nsecrets_to_type: [g]\n"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := ApplyProfile(p, "x", "2", specs, specs)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(plan.AskAgainIDs, ",") != "c,n,s" || len(plan.ResolvedAnswers) != 0 || len(plan.SecretsToType) != 0 || len(plan.ChangedDefaults) != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	// 5 from YAML (int) is the default 5 from JSON (float64).
	if got := ExportProfile("x", "1", map[string]any{"n": 5}, nil, specs); len(got.Answers) != 0 {
		t.Fatalf("a default was exported: %v", got.Answers)
	}
}

func TestParseProfileIsBounded(t *testing.T) {
	if _, err := ParseProfile(make([]byte, maxProfileBytes+1)); err == nil {
		t.Fatal("an oversized profile was read")
	}
}
