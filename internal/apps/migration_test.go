package apps

import (
	"testing"
)

func TestExportImportConfigBundle(t *testing.T) {
	bundle, err := ExportConfigBundle([]ExportAppInput{
		{
			ID:       "immich",
			Version:  "1.2.0",
			Values:   map[string]string{"port": "2283", "tz": "Europe/Rome", "log_level": "info"},
			Defaults: map[string]string{"port": "2283", "log_level": "info"},
			Secrets:  map[string]string{"db_password": "s3cr3t-value"},
		},
	}, "migration-pass", 4)
	if err != nil {
		t.Fatalf("ExportConfigBundle failed: %v", err)
	}

	// Single node: skips suggestion.
	singlePlan, err := ImportConfigBundle(bundle, "migration-pass", []NodeCandidate{
		{ID: "hub", Online: true, DockerReady: true, FreeMemMB: 2048, FreeDiskMB: 10000},
	})
	if err != nil {
		t.Fatalf("ImportConfigBundle single node failed: %v", err)
	}
	if len(singlePlan.Placements) != 1 {
		t.Fatalf("expected 1 placement, got %d", len(singlePlan.Placements))
	}
	app := singlePlan.Placements[0].App
	if len(app.Overrides) != 1 || app.Overrides["tz"] != "Europe/Rome" {
		t.Fatalf("expected only non-default override tz, got %+v", app.Overrides)
	}
	if app.Secrets["db_password"] != "s3cr3t-value" {
		t.Fatalf("expected decrypted secret")
	}
	if singlePlan.Placements[0].SuggestedNodeID != "" {
		t.Fatalf("expected empty SuggestedNodeID for single node, got %q", singlePlan.Placements[0].SuggestedNodeID)
	}

	// Multi-node: suggests best capable node (skips pure-hub and offline).
	multiPlan, err := ImportConfigBundle(bundle, "migration-pass", []NodeCandidate{
		{ID: "hub", Online: true, DockerReady: true, PureHub: true, FreeMemMB: 8192, FreeDiskMB: 50000},
		{ID: "node-a", Online: true, DockerReady: true, FreeMemMB: 1024, FreeDiskMB: 5000},
		{ID: "node-b", Online: true, DockerReady: true, FreeMemMB: 4096, FreeDiskMB: 20000},
	})
	if err != nil {
		t.Fatalf("ImportConfigBundle multi node failed: %v", err)
	}
	if multiPlan.Placements[0].SuggestedNodeID != "node-b" {
		t.Fatalf("expected node-b suggested, got %q", multiPlan.Placements[0].SuggestedNodeID)
	}
}

func TestImportComposeStackStrictECO3(t *testing.T) {
	compose := `
services:
  web:
    image: nginx:1.27
    privileged: true
    ports:
      - "8080:80"
    volumes:
      - app_data:/var/lib/app
    environment:
      APP_TOKEN: secret123
volumes:
  app_data:
`
	plan, err := ImportComposeStack(compose, "")
	if err != nil {
		t.Fatalf("ImportComposeStack failed: %v", err)
	}
	if plan.OK || len(plan.Violations) == 0 {
		t.Fatalf("expected ECO-3 violation for privileged: true, got %+v", plan)
	}
	if plan.Violations[0].Suggestion == "" {
		t.Fatalf("expected actionable suggestion on violation")
	}
}
