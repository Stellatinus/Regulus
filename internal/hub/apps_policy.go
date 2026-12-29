package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/store"
	"github.com/CodexCircle/Regulus/internal/update"
)

// StoreAppCatalog reads verified store catalog metadata for installed apps
// (#845, #805). *store.Service implements it.
type StoreAppCatalog interface {
	AppCatalogInfo(ctx context.Context, id string) (store.AppCatalogEntry, bool)
}

const settingAppsUpdatePolicy = "apps.update_policy"

// AppsPolicyStore persists per-app update confirmation overrides (#845).
type AppsPolicyStore interface {
	GetUpdateConfirm(ctx context.Context, node, appID string) (confirm bool, overridden bool)
	SetUpdateConfirm(ctx context.Context, node, appID string, confirm *bool) error
}

func appPolicyKey(node, appID string) string {
	if node == "" {
		node = BuiltinAgentID
	}
	return node + "/" + appID
}

// GetUpdateConfirm reports whether node/appID has an administrator override
// in the settings table for update confirmation (#845).
func (h *Hub) GetUpdateConfirm(ctx context.Context, node, appID string) (bool, bool) {
	h.appsPolicyMu.Lock()
	defer h.appsPolicyMu.Unlock()
	raw, ok, err := h.setting(ctx, settingAppsUpdatePolicy)
	if err != nil || !ok {
		return false, false
	}
	var m map[string]bool
	if json.Unmarshal([]byte(raw), &m) != nil {
		return false, false
	}
	v, has := m[appPolicyKey(node, appID)]
	return v, has
}

// SetUpdateConfirm saves or clears (when confirm == nil) an administrator
// override for update confirmation on node/appID (#845).
func (h *Hub) SetUpdateConfirm(ctx context.Context, node, appID string, confirm *bool) error {
	h.appsPolicyMu.Lock()
	defer h.appsPolicyMu.Unlock()
	m := map[string]bool{}
	if raw, ok, err := h.setting(ctx, settingAppsUpdatePolicy); err == nil && ok {
		_ = json.Unmarshal([]byte(raw), &m)
	} else if err != nil {
		return err
	}
	k := appPolicyKey(node, appID)
	if confirm == nil {
		delete(m, k)
	} else {
		m[k] = *confirm
	}
	b, _ := json.Marshal(m)
	return h.putSetting(ctx, settingAppsUpdatePolicy, string(b))
}

// resolveUpdateConfirm returns the effective update-confirmation setting for
// (node, id) and whether it comes from an administrator "override" or the
// "catalog" default (#845).
func resolveUpdateConfirm(ctx context.Context, policy AppsPolicyStore, cat StoreAppCatalog, node, id, targetVersion, curVersion string) (bool, string) {
	if policy != nil {
		if v, overridden := policy.GetUpdateConfirm(ctx, node, id); overridden {
			return v, "override"
		}
	}
	if cat != nil {
		if entry, ok := cat.AppCatalogInfo(ctx, id); ok {
			if targetVersion != "" {
				if c, has := entry.VersionConfirm[targetVersion]; has {
					return c, "catalog"
				}
			}
			if curVersion != "" {
				if c, has := entry.VersionConfirm[curVersion]; has {
					return c, "catalog"
				}
			}
			return entry.AuthorConfirm, "catalog"
		}
	}
	return false, "catalog"
}

func slicesEqualUnordered(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	ac := append([]string(nil), a...)
	bc := append([]string(nil), b...)
	slices.Sort(ac)
	slices.Sort(bc)
	return slices.Equal(ac, bc)
}

// enrichAppsOverview annotates non-custom installed apps with their effective
// update confirmation policy and any available store update or image digest
// change (#845, #805).
func enrichAppsOverview(ctx context.Context, node string, ov apps.Overview, policy AppsPolicyStore, cat StoreAppCatalog) apps.Overview {
	if len(ov.Apps) == 0 {
		return ov
	}
	if node == "" {
		node = BuiltinAgentID
	}
	appsCopy := make([]apps.AppStatus, len(ov.Apps))
	copy(appsCopy, ov.Apps)
	for i := range appsCopy {
		a := &appsCopy[i]
		if a.Custom {
			continue
		}
		catID := a.CatalogID
		if catID == "" {
			catID = a.ID
		}
		var targetVer string
		if cat != nil {
			if entry, ok := cat.AppCatalogInfo(ctx, catID); ok {
				if a.Publish == nil && entry.Publish != nil {
					a.Publish = entry.Publish
					a.ReinstallNeeded = true
					a.ReinstallAvailable = entry.Latest != ""
				}
				if entry.Latest != "" {
					curV, curErr := update.ParseVersion(a.Version)
					latV, latErr := update.ParseVersion(entry.Latest)
					if curErr == nil && latErr == nil {
						switch {
						case latV.Compare(curV) > 0:
							a.UpdateAvailable = entry.Latest
							a.UpdateImages = entry.Images
							a.UpdatePermissions = entry.Permissions
							targetVer = entry.Latest
						case latV.Compare(curV) == 0 && len(a.Images) > 0 && len(entry.Images) > 0 && !slicesEqualUnordered(a.Images, entry.Images):
							a.UpdateDigestNotice = true
						}
					}
				}
			}
		}
		a.UpdateConfirm, a.UpdateConfirmSource = resolveUpdateConfirm(ctx, policy, cat, node, a.ID, targetVer, a.Version)
		if a.UpdateConfirmSource == "catalog" && catID != a.ID {
			a.UpdateConfirm, a.UpdateConfirmSource = resolveUpdateConfirm(ctx, policy, cat, node, catID, targetVer, a.Version)
		}
	}
	ov.Apps = appsCopy
	return ov
}

type updatePolicyBody struct {
	Confirm *bool `json:"confirm"`
}

// appsUpdatePolicyHandler serves PUT /api/apps/{id}/update-policy: saves or
// resets whether updating a store app asks for confirmation first (#845).
func appsUpdatePolicyHandler(n AppsNodes, policy AppsPolicyStore, cat StoreAppCatalog, record func(context.Context, string, string, string, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := appsManager(w, r, n)
		if !ok {
			return
		}
		if policy == nil {
			noApps(w)
			return
		}
		var b updatePolicyBody
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&b); err != nil {
			writeJSONErrorCode(w, http.StatusBadRequest, "the request body is not valid JSON", codeInvalidJSON)
			return
		}
		id := r.PathValue("id")
		if !apps.ValidID(id) {
			writeAppsError(w, &apps.Error{Code: apps.ErrNotFound, Msg: "no such app"})
			return
		}
		ov := m.Overview(r.Context())
		var cur *apps.AppStatus
		for i := range ov.Apps {
			if ov.Apps[i].ID == id {
				cur = &ov.Apps[i]
				break
			}
		}
		if cur == nil {
			writeAppsError(w, &apps.Error{Code: apps.ErrNotFound, Msg: id + " is not installed"})
			return
		}
		if cur.Custom {
			writeAppsError(w, &apps.Error{
				Code: apps.ErrHelperFailed, Helper: apps.CodeCustomApp,
				Msg: "custom apps cannot be updated from the store", Args: map[string]string{"app": id},
			})
			return
		}
		node := appsNode(r)
		if node == "" {
			node = BuiltinAgentID
		}
		if err := policy.SetUpdateConfirm(r.Context(), node, id, b.Confirm); err != nil {
			writeInternal(w)
			return
		}
		catID := cur.CatalogID
		if catID == "" {
			catID = id
		}
		targetVer := ""
		if cat != nil {
			if entry, ok := cat.AppCatalogInfo(r.Context(), catID); ok {
				targetVer = entry.Latest
			}
		}
		eff, src := resolveUpdateConfirm(r.Context(), policy, cat, node, id, targetVer, cur.Version)
		if src == "catalog" && catID != id {
			eff, src = resolveUpdateConfirm(r.Context(), policy, cat, node, catID, targetVer, cur.Version)
		}
		if record != nil {
			detail := "catalog default"
			if b.Confirm != nil {
				if *b.Confirm {
					detail = "confirm=true"
				} else {
					detail = "confirm=false"
				}
			}
			target := id
			if node != BuiltinAgentID {
				target = node + "/" + id
			}
			record(r.Context(), storeActor(r), apps.EventUpdatePolicyChanged, target, detail)
		}
		writeJSONBody(w, http.StatusOK, map[string]any{
			"id":                    id,
			"node":                  node,
			"update_confirm":        eff,
			"update_confirm_source": src,
		})
	}
}
