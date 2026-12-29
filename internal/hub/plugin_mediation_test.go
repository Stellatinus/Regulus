package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/storage"
	"github.com/CodexCircle/Regulus/internal/store"
	pluginv1 "github.com/Stellatinus/Regulus/sdk/gen/regulus/plugin/v1"
)

func TestPluginMediationAndGrantsEndpoints(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	pluginsDir := t.TempDir()
	grantsDir := t.TempDir()

	pdir := filepath.Join(pluginsDir, "mira", "1.0.0")
	if err := os.MkdirAll(filepath.Join(pdir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("1.0.0", filepath.Join(pluginsDir, "mira", "current")); err != nil {
		t.Fatal(err)
	}
	manifest := `id: mira
version: 1.0.0
name: Mira
api: 1
components:
  hub:
    command: bin/mira
limits:
  memory_max: 256M
folder_grants:
  - name: spool
    path: /var/spool/mail
    mode: ro
    reason:
      en: Read mail spool
`
	if err := os.WriteFile(filepath.Join(pdir, "plugin.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	// Seed mediation counter and effect.
	t0 := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	if _, _, err := storage.RecordPluginAPICall(context.Background(), h.db, "mira", "inventory.disks", true, t0); err != nil {
		t.Fatal(err)
	}
	eff, err := storage.RecordPluginEffect(context.Background(), h.db, "mira", "notify.channel.create", "chan-1", "notify.channel.delete", t0)
	if err != nil {
		t.Fatal(err)
	}

	admin := newAPI(t, h, "admin")
	admin.handler = NewHandler(Deps{
		UI:                fstest.MapFS{},
		Agents:            h,
		Layouts:           h,
		Log:               quiet(),
		Auth:              h.auth,
		Fleet:             h,
		Updates:           h.updates,
		Rollout:           h,
		Plugins:           h,
		PluginsDir:        pluginsDir,
		PluginMediationDB: h.db,
		PluginGrantsDir:   grantsDir,
		Version:           h.version,
		Certificates:      h,
	})

	// 1. GET /api/plugins/mira/mediation
	rec := admin.do("GET", "/api/plugins/mira/mediation", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET mediation: %d %s", rec.Code, rec.Body.String())
	}
	var med struct {
		Counters []storage.PluginAPICounter `json:"counters"`
		Effects  []storage.PluginEffect     `json:"effects"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &med); err != nil {
		t.Fatal(err)
	}
	if len(med.Counters) != 1 || len(med.Effects) != 1 || med.Effects[0].ID != eff.ID {
		t.Fatalf("unexpected mediation response: %+v", med)
	}

	// 2. POST /api/plugins/mira/effects/{id}/undo
	rec = admin.do("POST", "/api/plugins/mira/effects/"+eff.ID+"/undo", map[string]any{})
	// Nothing runs the inverse yet: the undo is refused and the record stays.
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "effect_not_invertible") {
		t.Fatalf("POST undo: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := storage.GetPluginEffect(context.Background(), h.db, "mira", eff.ID); err != nil {
		t.Fatalf("the effect record was lost: %v", err)
	}

	// 3. GET /api/plugins/mira/grants shows pending_approval=true
	rec = admin.do("GET", "/api/plugins/mira/grants", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET grants: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"pending_approval":true`) {
		t.Fatalf("expected pending_approval=true, got %s", rec.Body.String())
	}

	// 4. POST /api/plugins/mira/grants/approve
	rec = admin.do("POST", "/api/plugins/mira/grants/approve", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST grants approve: %d %s", rec.Code, rec.Body.String())
	}
	rec = admin.do("GET", "/api/plugins/mira/grants", nil)
	if !strings.Contains(rec.Body.String(), `"pending_approval":false`) {
		t.Fatalf("expected pending_approval=false after approval, got %s", rec.Body.String())
	}
}

type fakeStoreDataRemover struct {
	fakeInstaller
	deletedWithData bool
}

func (f *fakeStoreDataRemover) RemoveWithOptions(_ context.Context, _, id string, deleteData bool) (store.Outcome, error) {
	f.deletedWithData = deleteData
	return store.Outcome{Plugin: id}, nil
}

func TestStoreRemoveDeleteDataRequiresConfirm(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPI(t, h, "admin")
	fi := &fakeStoreDataRemover{}
	admin.handler = NewHandler(Deps{
		UI:             fstest.MapFS{},
		Agents:         h,
		Layouts:        h,
		Log:            quiet(),
		Auth:           h.auth,
		Fleet:          h,
		Updates:        h.updates,
		Rollout:        h,
		StoreInstaller: fi,
		Version:        h.version,
		Certificates:   h,
	})
	admin.reauth()

	// Missing confirm must be refused.
	rec := admin.do("DELETE", "/api/store/plugins/mira?delete_data=true", map[string]any{})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "confirm_required") {
		t.Fatalf("expected confirm_required, got %d %s", rec.Code, rec.Body.String())
	}
	// Matching confirm succeeds and passes deleteData=true.
	rec = admin.do("DELETE", "/api/store/plugins/mira?delete_data=true&confirm=mira", map[string]any{})
	if rec.Code != http.StatusOK || !fi.deletedWithData {
		t.Fatalf("expected 200 and deletedWithData=true, got %d %s (%v)", rec.Code, rec.Body.String(), fi.deletedWithData)
	}
}

func TestPluginMediationNotifyHooksAndUndo(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	var undone []string
	pm := &pluginMediation{
		db:   h.db,
		auth: h.auth,
		inverseHandlers: map[string]func(ctx context.Context, targetID string) error{
			"notify.channel.delete": func(_ context.Context, targetID string) error {
				undone = append(undone, targetID)
				return nil
			},
		},
	}

	srv := plugin.NewHostNotifyServer(
		"mira",
		&plugin.NotificationsSpec{Categories: []string{"backup"}, MaxPerHour: 5},
		func(_ context.Context, _, _, _, _, _ string) (bool, string, bool) {
			return true, "", false
		},
		nil,
	)
	srv.SetCallCounter(pm.RecordCall)

	// An allowed call is counted, without storing message content (SEC-12).
	resp, err := srv.Notify(context.Background(), &pluginv1.HostNotifyRequest{
		Category: "backup",
		Title:    "Secret Title",
		Body:     "Secret Body",
	})
	if err != nil || !resp.GetAccepted() {
		t.Fatalf("Notify allowed = (%+v, %v), want accepted", resp, err)
	}
	// Denied category records denied call and writes one audit entry per hour (SEC-12).
	resp, err = srv.Notify(context.Background(), &pluginv1.HostNotifyRequest{
		Category: "forbidden",
		Title:    "Secret Title",
		Body:     "Secret Body",
	})
	if err != nil || resp.GetAccepted() {
		t.Fatalf("Notify denied = (%+v, %v), want denied", resp, err)
	}
	// Second denied call within the same hour increments counter without a second audit entry.
	resp, err = srv.Notify(context.Background(), &pluginv1.HostNotifyRequest{
		Category: "forbidden",
		Title:    "Another Secret",
		Body:     "Another Body",
	})
	if err != nil || resp.GetAccepted() {
		t.Fatalf("Notify denied 2 = (%+v, %v), want denied", resp, err)
	}

	counters, effects, err := storage.ListPluginMediation(context.Background(), h.db, "mira")
	if err != nil {
		t.Fatalf("ListPluginMediation: %v", err)
	}
	if len(counters) != 1 || counters[0].Calls != 1 || counters[0].Denied != 2 || counters[0].LastCallAt == "" || counters[0].LastDeniedAt == "" {
		t.Fatalf("unexpected counters: %+v", counters)
	}
	if len(effects) != 0 {
		t.Fatalf("a notification must not record an effect: %+v", effects)
	}

	entries, err := h.auth.Audit(context.Background(), 50)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	var deniedAudits int
	for _, e := range entries {
		if strings.Contains(e.Detail, "Secret") || strings.Contains(fmt.Sprint(e.Args), "Secret") {
			t.Fatalf("audit entry leaked value content: %+v", e)
		}
		if e.Event == auth.EventPluginPermissionDenied && e.Target == "mira" {
			deniedAudits++
			if e.Code != auth.CodePluginPermissionDenied {
				t.Fatalf("unexpected audit code: %+v", e)
			}
		}
	}
	if deniedAudits != 1 {
		t.Fatalf("expected 1 once-per-hour denied audit entry, got %d", deniedAudits)
	}

	// Register an invertible effect and verify undo runs inverseHandlers and removes record.
	invEff, err := pm.RecordEffect(context.Background(), "mira", "notify.channel.create", "chan-42", "notify.channel.delete")
	if err != nil {
		t.Fatal(err)
	}
	admin := newAPI(t, h, "admin")
	admin.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.SetPathValue("id", "mira")
		r.SetPathValue("effectId", invEff.ID)
		pm.undoEffectHandler(w, r)
	})
	rec := admin.do("POST", "/api/plugins/mira/effects/"+invEff.ID+"/undo", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("undo invertible effect: %d %s", rec.Code, rec.Body.String())
	}
	if len(undone) != 1 || undone[0] != "chan-42" {
		t.Fatalf("inverse handler calls = %v, want [chan-42]", undone)
	}
	if _, err := storage.GetPluginEffect(context.Background(), h.db, "mira", invEff.ID); err == nil {
		t.Fatal("expected undone effect record to be deleted")
	}

	// Exceeding MaxPluginEffectsPerPlugin refuses new effects with a cap error (ENG-6).
	for i := 0; i < storage.MaxPluginEffectsPerPlugin; i++ {
		if _, err := pm.RecordEffect(context.Background(), "mira", "notify.channel.create", fmt.Sprintf("chan-%d", i), ""); err != nil {
			t.Fatalf("RecordEffect %d: %v", i, err)
		}
	}
	if _, err := pm.RecordEffect(context.Background(), "mira", "notify.channel.create", "chan-overflow", ""); !errors.Is(err, storage.ErrPluginEffectsCapReached) {
		t.Fatalf("expected ErrPluginEffectsCapReached, got %v", err)
	}
}
