package hub

import (
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/CodexCircle/Regulus/internal/auth"
)

func TestDiskLifecycleSmartScanAndPartitions(t *testing.T) {
	h := startHub(t)
	a := newAPI(t, h, auth.RoleAdmin)
	a.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Log: quiet(), Auth: h.auth, DiskLifecycle: h})

	// Unknown disk -> 404.
	rec := a.do("POST", "/api/disks/unknown-key/smart-scan", map[string]any{})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown disk, got %d: %s", rec.Code, rec.Body.String())
	}

	// Insert a disk whose agent is offline -> 409 node_offline.
	if _, err := h.db.Exec(`
		INSERT INTO disks (identity_key, kind, identifiable, agent_id, device, vendor, model, serial, transport, size_bytes, present, first_seen, last_seen)
		VALUES ('model-serial:test|123', 'physical', 1, 'offline-node', 'sda', 'Test', 'Model', '123', 'sata', 1000000, 1, '2026-12-01T00:00:00Z', '2026-12-30T00:00:00Z')
	`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(`
		INSERT INTO service_disk_space (agent_id, unit, path, kind, mount_point, fs_type, device, disk_key, bytes, status, collected_at)
		VALUES ('offline-node', 'docker', '/var/lib/docker', 'dir', '/', 'ext4', 'sda1', 'model-serial:test|123', 42000, 'ok', 1735516800)
	`); err != nil {
		t.Fatal(err)
	}

	rec = a.do("POST", "/api/disks/model-serial:test%7C123/smart-scan", map[string]any{})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when node is offline, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify AllDisks includes the partition slice from service_disk_space.
	all, err := h.AllDisks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Disks) != 1 || len(all.Disks[0].Partitions) != 1 || all.Disks[0].Partitions[0].UsedBytes != 42000 {
		t.Fatalf("expected 1 disk with 1 partition slice, got %+v", all.Disks)
	}
}
