package store

import (
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/automation"
)

func TestAutomationsCatalogueAndParse(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	raw := []byte(`{
		"format": 1,
		"source": "regulus-automations",
		"issued_at": "2026-12-30T11:00:00Z",
		"expires": "2026-12-31T11:00:00Z",
		"automations": [
			{
				"id": "notify-updates",
				"name": "Notify Updates",
				"description": "Send a message when apt updates arrive",
				"category": "notifications",
				"versions": [
					{
						"version": "1.0.0",
						"channel": "stable",
						"permissions": ["updates.read", "notify.send"],
						"definition": {
							"version": 1,
							"id": "notify-updates",
							"name": "Notify Updates"
						}
					},
					{
						"version": "1.1.0-alpha.1",
						"channel": "alpha",
						"yanked": true,
						"definition": {
							"id": "notify-updates",
							"name": "Notify Updates"
						}
					}
				]
			}
		]
	}`)
	ix, err := ParseAutomationsIndex(raw, now)
	if err != nil {
		t.Fatalf("ParseAutomationsIndex failed: %v", err)
	}
	got := AutomationsCatalogue(ix, "regulus-automations", map[string]string{"notify-updates": "1.0.0"})
	if len(got) != 1 {
		t.Fatalf("expected 1 automation, got %d", len(got))
	}
	if got[0].Latest == nil || *got[0].Latest != "1.0.0" {
		t.Fatalf("expected latest 1.0.0 (skipping yanked), got %v", got[0].Latest)
	}
	if got[0].Installed == nil || got[0].Installed.Version != "1.0.0" {
		t.Fatalf("expected installed 1.0.0, got %+v", got[0].Installed)
	}
	if len(got[0].Permissions) != 2 {
		t.Fatalf("expected 2 permissions, got %v", got[0].Permissions)
	}
	_ = automation.Definition{}
}
