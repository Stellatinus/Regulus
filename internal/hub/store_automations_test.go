package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/automation"
	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
	"github.com/CodexCircle/Regulus/internal/store"
)

type fakeAutoCatalogueStore struct {
	cat store.CatalogueJSON
}

func (f fakeAutoCatalogueStore) Catalogue(context.Context) store.CatalogueJSON { return f.cat }

func TestStoreAutomationsPermissionsAndInstall(t *testing.T) {
	latest := "1.0.0"
	cat := store.CatalogueJSON{
		Sources: []store.SourceJSON{
			{Name: "regulus-plugins", Type: "plugins", State: store.StateOK},
			{Name: "regulus-automations", Type: "automations", State: store.StateOK},
		},
		Automations: []store.AutomationJSON{
			{
				ID:          "auto-1",
				Name:        "Auto 1",
				Description: "Test automation",
				Source:      "regulus-automations",
				Channel:     "stable",
				Latest:      &latest,
				Permissions: []string{"servers.read"},
				Definition: automation.Definition{
					Version: 1,
					ID:      "auto-1",
					Name:    "Auto 1",
					Node:    "all",
					Trigger: automation.Trigger{Kind: "schedule.daily", Param: "03:00"},
					Actions: []automation.Action{{Kind: "notify", Detail: "hi"}},
				},
			},
		},
	}

	h := startHub(t)
	_ = newAPI(t, h, auth.RoleAdmin)
	ctx := context.Background()
	users, err := h.auth.Users(ctx)
	if err != nil || len(users) == 0 {
		t.Fatalf("users: %v", err)
	}
	admin := users[0]
	db := storagetest.Open(t, t.TempDir())
	autoStore := automation.NewStore(db, db)
	if _, err := h.auth.CreateRole(ctx, admin, "auto-only", "", []string{auth.PermAutomationsManage}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.auth.CreateUser(ctx, admin, "autouser", "correct horse battery", auth.Role("auto-only")); err != nil {
		t.Fatal(err)
	}
	_, session, _, err := h.auth.Login(ctx, "1.1.1.1", "autouser", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(Deps{
		UI:          fstest.MapFS{},
		Agents:      h,
		Layouts:     h,
		Log:         quiet(),
		Auth:        h.auth,
		Store:       fakeAutoCatalogueStore{cat: cat},
		Automations: autoStore,
	})
	autoUser := &api{t: t, handler: handler, cookie: &http.Cookie{Name: auth.CookieName, Value: session}}

	rec := autoUser.do("GET", "/api/store", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for automations-only user, got %d: %s", rec.Code, rec.Body.String())
	}
	var got store.CatalogueJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Automations) != 1 || len(got.Sources) != 1 || got.Sources[0].Type != "automations" {
		t.Fatalf("expected only automations source & item, got %+v", got)
	}

	// Install creates automation disabled by default (ECO-4).
	rec = autoUser.do("POST", "/api/store/automations/auto-1/install", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on install, got %d: %s", rec.Code, rec.Body.String())
	}
	var installed automation.Record
	if err := json.Unmarshal(rec.Body.Bytes(), &installed); err != nil {
		t.Fatal(err)
	}
	if installed.Definition.Enabled {
		t.Fatal("installed automation must start disabled (ECO-4)")
	}
}
