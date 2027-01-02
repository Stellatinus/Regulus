package hub

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/store"
)

// StoreSource is the plugin store's read side (internal/store). *store.Service
// implements it.
type StoreSource interface {
	Catalogue(ctx context.Context) store.CatalogueJSON
}

// StoreInstaller is the store's write side: install, update and remove a
// plugin. *store.Installer implements it.
type StoreInstaller interface {
	Install(ctx context.Context, by, id, version, source string) (store.Outcome, error)
	Update(ctx context.Context, by, id, version string) (store.Outcome, error)
	Remove(ctx context.Context, by, id string) (store.Outcome, error)
}

type storeDataRemover interface {
	RemoveWithOptions(ctx context.Context, by, id string, deleteData bool) (store.Outcome, error)
}

// storeRepairer is what an installer that can repair a plugin adds to
// StoreInstaller (*store.Installer does, #573); separate, like
// storeProgressSource, so a stand-in installer need not implement it.
type storeRepairer interface {
	Diagnose(id string) (store.Diagnosis, error)
	Repair(ctx context.Context, by, id string) (store.Outcome, error)
}

// storeRollbacker is what an installer that can roll a plugin back adds to
// StoreInstaller (*store.Installer does, #517).
type storeRollbacker interface {
	Rollback(ctx context.Context, by, id string) (store.Outcome, error)
}

// storePinner is what an installer that can pin a plugin version adds to
// StoreInstaller (*store.Installer does, #517).
type storePinner interface {
	Pin(ctx context.Context, by, id string) (store.Outcome, error)
	Unpin(ctx context.Context, by, id string) (store.Outcome, error)
}

// storeProgressSource is what an installer that reports progress adds to
// StoreInstaller (*store.Installer does). It is a separate interface so a
// stand-in installer need not implement it.
type storeProgressSource interface {
	Progress() (store.Progress, bool)
}

// storeProgressHandler serves GET /api/store/progress: where the install,
// update or removal in progress is, or how the last one ended (kept for a
// minute), the same for every administrator and after a reload of the page
// (#530). {"progress": null} when there is none.
func storeProgressHandler(in StoreInstaller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var out struct {
			Progress *store.Progress `json:"progress"`
		}
		if src, ok := in.(storeProgressSource); ok && in != nil {
			if p, ok := src.Progress(); ok {
				out.Progress = &p
			}
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

// storeHandler serves GET /api/store: the sources with their state and the
// plugins or apps they offer, filtered by the caller's permissions (#806).
func storeHandler(src StoreSource, in StoreInstaller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out := store.CatalogueJSON{Sources: []store.SourceJSON{}, Plugins: []store.PluginJSON{}, Apps: []store.AppJSON{}, Automations: []store.AutomationJSON{}}
		if src != nil {
			out = src.Catalogue(r.Context())
		}
		if out.Sources == nil {
			out.Sources = []store.SourceJSON{}
		}
		if out.Plugins == nil {
			out.Plugins = []store.PluginJSON{}
		}
		if out.Apps == nil {
			out.Apps = []store.AppJSON{}
		}
		if out.Automations == nil {
			out.Automations = []store.AutomationJSON{}
		}
		canPlugins, canApps, canAutomations := true, true, true
		if u, ok := auth.UserFrom(r.Context()); ok {
			canPlugins = u.Can(auth.PermPluginsManage)
			canApps = u.Can(auth.PermAppsManage)
			canAutomations = u.Can(auth.PermAutomationsManage)
		}
		if !canPlugins || !canApps || !canAutomations {
			kept := make([]store.SourceJSON, 0, len(out.Sources))
			for _, s := range out.Sources {
				switch s.Type {
				case "apps":
					if canApps {
						kept = append(kept, s)
					}
				case "automations":
					if canAutomations {
						kept = append(kept, s)
					}
				default:
					if canPlugins {
						kept = append(kept, s)
					}
				}
			}
			out.Sources = kept
		}
		if !canPlugins {
			out.Plugins = []store.PluginJSON{}
		}
		if !canApps {
			out.Apps = []store.AppJSON{}
			out.AppNodes = nil
		}
		if !canAutomations {
			out.Automations = []store.AutomationJSON{}
		}
		if canPlugins {
			if rd, ok := in.(storeReadiness); ok && in != nil {
				ready := rd.Readiness()
				out.Installer = &ready
			}
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

// StoreAppSource downloads and checks the package of an app of the store.
// *store.Service implements it.
type StoreAppSource interface {
	AppPackage(ctx context.Context, id, version string) (store.AppPackage, error)
}

// StoreAppScreenshots looks up verified screenshot metadata from signed app indices (#906).
type StoreAppScreenshots interface {
	AppScreenshot(ctx context.Context, id string, idx int) (store.AppScreenshot, bool)
}

// storeAppDetailHandler serves GET /api/store/apps/{id}: returns the single app
// sheet from the signed index with hub-origin screenshot URLs only (#906, SEC-13).
func storeAppDetailHandler(src StoreSource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if src == nil {
			writeJSONError(w, http.StatusNotFound, "app not found")
			return
		}
		id := r.PathValue("id")
		cat := src.Catalogue(r.Context())
		for _, a := range cat.Apps {
			if a.ID == id {
				writeJSONBody(w, http.StatusOK, a)
				return
			}
		}
		writeJSONError(w, http.StatusNotFound, "app not found")
	}
}

// storeAppScreenshotHandler serves GET /api/store/apps/{id}/screenshots/{index}:
// fetches the screenshot on the hub, verifies its SHA-256 against the signed
// index, and serves it from the hub's own origin (#906, SEC-8, SEC-13).
func storeAppScreenshotHandler(ss StoreAppScreenshots, cache *store.ScreenshotCache) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ss == nil || cache == nil {
			http.NotFound(w, r)
			return
		}
		id := r.PathValue("id")
		idxStr := r.PathValue("index")
		idx, err := strconv.Atoi(idxStr)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		meta, ok := ss.AppScreenshot(r.Context(), id, idx)
		if !ok {
			http.NotFound(w, r)
			return
		}
		vs, err := cache.Get(r.Context(), id, idx, meta)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", vs.ContentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(vs.Data)
	}
}

// storeAppInstallHandler serves POST /api/store/apps/{id}/install with the
// optional body {"version": "..."} (the latest compatible one without it) and
// the query parameter node, as the Apps page has. The hub downloads the
// package, checks it against the signed index, and hands its manifest to the
// apps service, which validates it as an official manifest and asks the
// helper of the node. It waits for the helper (an image can take minutes to
// pull).
func storeAppInstallHandler(src StoreAppSource, n AppsNodes) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if src == nil {
			noApps(w)
			return
		}
		m, ok := appsManager(w, r, n)
		if !ok {
			return
		}
		b, ok := readStoreBody(w, r)
		if !ok {
			return
		}
		pkg, err := src.AppPackage(r.Context(), r.PathValue("id"), b.Version)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		out, err := m.InstallCatalogPackage(r.Context(), storeActor(r), apps.CatalogPackage{
			ID:          pkg.ID,
			Instance:    b.Instance,
			Version:     pkg.Version,
			Source:      pkg.Source,
			Manifest:    pkg.Manifest,
			IndexJSON:   pkg.IndexJSON,
			IndexBundle: pkg.IndexBundle,
			PackageTGZ:  pkg.PackageTGZ,
		})
		if err != nil {
			writeAppsError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

// storeAppUpdateHandler serves POST /api/store/apps/{id}/update: updates an
// installed store app to a newer verified catalog version with health-check
// rollback (#805, #807) and checks update confirmation when automatic (#845).
func storeAppUpdateHandler(src StoreAppSource, n AppsNodes, policy AppsPolicyStore, cat StoreAppCatalog) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if src == nil {
			noApps(w)
			return
		}
		m, ok := appsManager(w, r, n)
		if !ok {
			return
		}
		b, ok := readStoreBody(w, r)
		if !ok {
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
		catalogID := cur.CatalogID
		if catalogID == "" {
			catalogID = id
		}
		pkg, err := src.AppPackage(r.Context(), catalogID, b.Version)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		if !b.Reinstall && cur.Version != "" && pkg.Version != "" && cur.Version == pkg.Version {
			writeAppsError(w, &apps.Error{Code: apps.ErrUpToDate, Msg: id + " is already on version " + pkg.Version})
			return
		}
		if b.Automatic {
			if confirm, _ := resolveUpdateConfirm(r.Context(), policy, cat, appsNode(r), id, pkg.Version, cur.Version); confirm {
				writeAppsError(w, &apps.Error{Code: apps.ErrUpdateConfirmRequired, Msg: id + " asks for confirmation before updating"})
				return
			}
		}
		out, err := m.UpdateCatalog(r.Context(), storeActor(r), apps.CatalogPackage{
			ID:          pkg.ID,
			Instance:    id,
			Version:     pkg.Version,
			Source:      pkg.Source,
			Manifest:    pkg.Manifest,
			IndexJSON:   pkg.IndexJSON,
			IndexBundle: pkg.IndexBundle,
			PackageTGZ:  pkg.PackageTGZ,
			Reinstall:   b.Reinstall,
		})
		if err != nil {
			writeAppsError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

// storeReadiness is what an installer that can say whether it will work adds
// to StoreInstaller (*store.Installer does).
type storeReadiness interface {
	Readiness() store.Readiness
}

type storeBody struct {
	Version   string `json:"version"`
	Instance  string `json:"instance"`
	Source    string `json:"source"`
	Automatic bool   `json:"automatic"`
	Reinstall bool   `json:"reinstall"`
}

// readStoreBody reads the optional JSON body of a store request. An empty body
// is the same as {}.
func readStoreBody(w http.ResponseWriter, r *http.Request) (storeBody, bool) {
	var b storeBody
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil && !errors.Is(err, io.EOF) {
		writeJSONErrorCode(w, http.StatusBadRequest, "the request body is not valid JSON", codeInvalidJSON)
		return b, false
	}
	return b, true
}

// storeStatus is the HTTP status of a refusal of the store, by its code.
func storeStatus(err error) int {
	var e *store.Error
	if !errors.As(err, &e) {
		return http.StatusInternalServerError
	}
	switch e.Code() {
	case store.ErrCodeNotFound, store.ErrCodeAppNotFound, store.ErrCodeNotInstalled:
		return http.StatusNotFound
	case store.ErrCodeSourceUnknown:
		return http.StatusBadRequest
	case store.ErrCodeAlreadyInstalled, store.ErrCodeBusy, store.ErrCodeUpToDate, store.ErrCodeSourceAmbiguous,
		store.ErrCodeNoSource, store.ErrCodePluginsOff, store.ErrCodeNeedsUnmet, store.ErrCodeRequiredBy,
		store.ErrCodeDependencyCycle, store.ErrCodePinned, store.ErrCodeNoPrevious:
		return http.StatusConflict
	case store.ErrCodeNoCompatible, store.ErrCodeVersionNotOffer, store.ErrCodeUnhealthy, store.ErrCodeRollbackUnhealthy:
		return http.StatusUnprocessableEntity
	case store.ErrCodeSourceUnavail, store.ErrCodeDownload:
		return http.StatusBadGateway
	case store.ErrCodeHelperTimeout:
		return http.StatusGatewayTimeout
	case store.ErrCodeHelperFailed:
		switch e.Helper {
		case store.CodeNotVerified, store.CodeIncompatible, store.CodeYanked, store.CodeChecksum, store.CodeUnsafePackage,
			store.CodeBadManifest, store.CodeBadRequest, store.CodeUnknownSource, store.CodeTestOnly:
			return http.StatusUnprocessableEntity
		case store.CodeAlreadyInstalled, store.CodeNotInstalled, store.CodeSourceMismatch, store.CodeHandInstalled,
			store.ErrCodeNeedsUnmet, store.ErrCodeRequiredBy, store.ErrCodeDependencyCycle, store.ErrCodeNoPrevious:
			return http.StatusConflict
		}
	}
	return http.StatusInternalServerError
}

// writeStoreError answers a refusal with its text and its stable code (and, if
// the root helper refused, its code as args.helper_code).
func writeStoreError(w http.ResponseWriter, err error) {
	var e *store.Error
	if errors.As(err, &e) {
		body := map[string]any{"error": e.Error(), "code": e.Code()}
		if args := e.Args(); len(args) > 0 {
			body["args"] = args
		}
		writeJSONBody(w, storeStatus(err), body)
		return
	}
	writeInternal(w)
}

func storeActor(r *http.Request) string {
	if u, ok := auth.UserFrom(r.Context()); ok {
		return u.Username
	}
	return ""
}

func noInstaller(w http.ResponseWriter) {
	writeJSONBody(w, http.StatusConflict, map[string]any{"error": "plugins are off on this hub", "code": store.ErrCodePluginsOff})
}

// storeInstallHandler serves POST /api/store/plugins/{id}/install with the
// optional body {"version": "...", "source": "..."}. It waits for the root
// helper and answers 200 with the outcome, or a refusal with a code.
func storeInstallHandler(in StoreInstaller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if in == nil {
			noInstaller(w)
			return
		}
		b, ok := readStoreBody(w, r)
		if !ok {
			return
		}
		out, err := in.Install(r.Context(), storeActor(r), r.PathValue("id"), b.Version, b.Source)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

// storeUpdateHandler serves POST /api/store/plugins/{id}/update with the
// optional body {"version": "..."}: the update comes from the source the
// plugin was installed from.
func storeUpdateHandler(in StoreInstaller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if in == nil {
			noInstaller(w)
			return
		}
		b, ok := readStoreBody(w, r)
		if !ok {
			return
		}
		out, err := in.Update(r.Context(), storeActor(r), r.PathValue("id"), b.Version)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

// storeRemoveHandler serves DELETE /api/store/plugins/{id}.
// State data is kept by default; delete_data=true requires confirm=<id> (ECO-5, SEC-4, #1126).
func storeRemoveHandler(in StoreInstaller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if in == nil {
			noInstaller(w)
			return
		}
		id := r.PathValue("id")
		del := false
		if v := r.URL.Query().Get("delete_data"); v != "" {
			if v != "true" && v != "false" {
				writeJSONErrorCode(w, http.StatusBadRequest, "delete_data must be true or false", codeInvalidJSON)
				return
			}
			del = v == "true"
		}
		if del {
			if r.URL.Query().Get("confirm") != id {
				writeJSONErrorCode(w, http.StatusBadRequest, "confirm=<plugin id> is required to delete plugin data", "confirm_required")
				return
			}
			if dr, ok := in.(storeDataRemover); ok {
				out, err := dr.RemoveWithOptions(r.Context(), storeActor(r), id, true)
				if err != nil {
					writeStoreError(w, err)
					return
				}
				writeJSONBody(w, http.StatusOK, out)
				return
			}
		}
		out, err := in.Remove(r.Context(), storeActor(r), id)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

// storeDiagnosisHandler serves GET /api/store/plugins/{id}/diagnosis: what is
// wrong with the plugin directory, before anything is changed (#573). It
// changes nothing.
func storeDiagnosisHandler(in StoreInstaller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rp, ok := in.(storeRepairer)
		if in == nil || !ok {
			noInstaller(w)
			return
		}
		d, err := rp.Diagnose(r.PathValue("id"))
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, d)
	}
}

// storeRollbackHandler serves POST /api/store/plugins/{id}/rollback: switches
// the plugin to the previous version kept on disk (#517). A rollback that does
// not become healthy is undone by the installer.
func storeRollbackHandler(in StoreInstaller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rb, ok := in.(storeRollbacker)
		if in == nil || !ok {
			noInstaller(w)
			return
		}
		if _, ok := readStoreBody(w, r); !ok {
			return
		}
		out, err := rb.Rollback(r.Context(), storeActor(r), r.PathValue("id"))
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

// storePinHandler serves POST /api/store/plugins/{id}/pin: pins the installed
// version so updates and rollbacks leave it alone (#517).
func storePinHandler(in StoreInstaller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := in.(storePinner)
		if in == nil || !ok {
			noInstaller(w)
			return
		}
		if _, ok := readStoreBody(w, r); !ok {
			return
		}
		out, err := p.Pin(r.Context(), storeActor(r), r.PathValue("id"))
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

// storeUnpinHandler serves DELETE /api/store/plugins/{id}/pin.
func storeUnpinHandler(in StoreInstaller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := in.(storePinner)
		if in == nil || !ok {
			noInstaller(w)
			return
		}
		out, err := p.Unpin(r.Context(), storeActor(r), r.PathValue("id"))
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

// storeRepairHandler serves POST /api/store/plugins/{id}/repair: it repairs a
// plugin the store cannot act on, through the root helper, and answers what it
// found and what it did.
func storeRepairHandler(in StoreInstaller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rp, ok := in.(storeRepairer)
		if in == nil || !ok {
			noInstaller(w)
			return
		}
		if _, ok := readStoreBody(w, r); !ok {
			return
		}
		out, err := rp.Repair(r.Context(), storeActor(r), r.PathValue("id"))
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

// storeAutomationInstallHandler serves POST /api/store/automations/{id}/install:
// installs an automation from the verified store catalogue into the hub's
// AutomationStore (disabled by default per ECO-4) and audits the install (SEC-12).
func storeAutomationInstallHandler(src StoreSource, st AutomationStore, audit func(ctx context.Context, actor, event, target, detail string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if src == nil || st == nil {
			writeJSONError(w, http.StatusServiceUnavailable, "automations store not available")
			return
		}
		if _, ok := readStoreBody(w, r); !ok {
			return
		}
		id := r.PathValue("id")
		cat := src.Catalogue(r.Context())
		var found *store.AutomationJSON
		for i := range cat.Automations {
			if cat.Automations[i].ID == id {
				found = &cat.Automations[i]
				break
			}
		}
		if found == nil {
			writeJSONError(w, http.StatusNotFound, "automation not found")
			return
		}
		def := found.Definition
		if def.ID == "" {
			def.ID = found.ID
		}
		if def.Name == "" {
			def.Name = found.Name
		}
		actor := storeActor(r)
		rec, err := st.Create(r.Context(), actor, def)
		if err != nil {
			writeJSONError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		if audit != nil {
			audit(r.Context(), actor, "automation_installed", rec.Definition.ID, "source="+found.Source)
		}
		writeJSONBody(w, http.StatusOK, rec)
	}
}
