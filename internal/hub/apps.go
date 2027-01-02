// apps.go serves the Apps page (#737 to #740): whether Docker is there, the
// installed apps, a custom app from the administrator's own Compose file, and
// start, stop, restart and remove. It takes no decision about containers: the
// work is internal/apps, and the root helper does it. See docs/apps.md.

package hub

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/CodexCircle/Regulus/internal/apps"
)

// AppsManager is what the Apps endpoints need. *apps.Service implements it.
type AppsManager interface {
	Overview(ctx context.Context) apps.Overview
	CheckCustom(name, text string) apps.Check
	CheckAutomated(name, text string) apps.Check
	RefreshStatus(ctx context.Context, by string) (apps.Outcome, error)
	InstallRuntime(ctx context.Context, by string) (apps.Outcome, error)
	InstallCustom(ctx context.Context, by, name, text string) (apps.Outcome, error)
	InstallCatalog(ctx context.Context, by, id, text string) (apps.Outcome, error)
	InstallCatalogPackage(ctx context.Context, by string, pkg apps.CatalogPackage) (apps.Outcome, error)
	UpdateCatalog(ctx context.Context, by string, pkg apps.CatalogPackage) (apps.Outcome, error)
	Start(ctx context.Context, by, id string) (apps.Outcome, error)
	Stop(ctx context.Context, by, id string) (apps.Outcome, error)
	Restart(ctx context.Context, by, id string) (apps.Outcome, error)
	Rollback(ctx context.Context, by, id string) (apps.Outcome, error)
	Remove(ctx context.Context, by, id string, deleteData bool) (apps.Outcome, error)
}

const codeAppsOff = "apps_off"

// appsManager is the manager of the node the request is about (the query
// parameter node; the hub's own machine without it). It answers the refusal
// itself when there is none.
func appsManager(w http.ResponseWriter, r *http.Request, n AppsNodes) (AppsManager, bool) {
	if n == nil {
		noApps(w)
		return nil, false
	}
	m, err := n.AppsFor(r.Context(), appsNode(r))
	if errors.Is(err, ErrAgentNotFound) {
		writeJSONBody(w, http.StatusNotFound, map[string]any{"error": "no such server", "code": "node_not_found"})
		return nil, false
	}
	if err != nil || m == nil {
		noApps(w)
		return nil, false
	}
	return m, true
}

func noApps(w http.ResponseWriter) {
	writeJSONBody(w, http.StatusConflict, map[string]any{"error": "apps are not available on this hub", "code": codeAppsOff})
}

// maxCustomBody bounds the request of a custom app: the file, plus the JSON
// around it.
const maxCustomBody = apps.MaxManifest + 4<<10

// AppHealthSource reads latest app health and card metrics reported via AppAPI (#1468).
type AppHealthSource interface {
	HealthFor(node, appID string) (AppHealthReport, bool)
}

// appsHandler serves GET /api/apps.
func appsHandler(n AppsNodes, policy AppsPolicyStore, cat StoreAppCatalog, health ...AppHealthSource) http.HandlerFunc {
	var hs AppHealthSource
	if len(health) > 0 {
		hs = health[0]
	}
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := appsManager(w, r, n)
		if !ok {
			return
		}
		node := appsNode(r)
		ov := enrichAppsOverview(r.Context(), node, m.Overview(r.Context()), policy, cat)
		ov = enrichAppsHealth(node, ov, hs)
		writeJSONBody(w, http.StatusOK, ov)
	}
}

func enrichAppsHealth(node string, ov apps.Overview, hs AppHealthSource) apps.Overview {
	if hs == nil || len(ov.Apps) == 0 {
		return ov
	}
	if node == "" {
		node = BuiltinAgentID
	}
	appsCopy := make([]apps.AppStatus, len(ov.Apps))
	copy(appsCopy, ov.Apps)
	for i := range appsCopy {
		a := &appsCopy[i]
		if rep, ok := hs.HealthFor(node, a.ID); ok {
			a.HealthStatus = rep.Status
			t := rep.UpdatedAt
			a.HealthLastSeen = &t
			if len(rep.Metrics) > 0 {
				a.Metrics = rep.Metrics
			}
		}
	}
	ov.Apps = appsCopy
	return ov
}

// appsRuntimesHandler serves GET /api/apps/runtimes: the container runtime of
// every connected node in one answer, so that the Apps page can say which
// machines have no Docker (#795).
func appsRuntimesHandler(n AppsNodes) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if n == nil {
			noApps(w)
			return
		}
		writeJSONBody(w, http.StatusOK, map[string]any{"nodes": n.AppsRuntimes(r.Context())})
	}
}

// appsStatus is the HTTP status of a refusal of the apps, by its code.
func appsStatus(err error) int {
	var e *apps.Error
	if !errors.As(err, &e) {
		return http.StatusInternalServerError
	}
	switch e.Code {
	case apps.ErrNotFound:
		return http.StatusNotFound
	case apps.ErrBadName:
		return http.StatusBadRequest
	case apps.ErrManifestRefused:
		return http.StatusUnprocessableEntity
	case apps.ErrAlreadyInstalled, apps.ErrBusy, apps.ErrHelperMissing, apps.ErrRuntimeMissing, apps.ErrNodeOffline, apps.ErrNodeTooOld,
		apps.ErrInstanceNodeUnsupported,
		apps.ErrUpToDate, apps.ErrUpdateConfirmRequired:
		return http.StatusConflict
	case apps.ErrUpdateRolledBack:
		return http.StatusBadGateway
	case apps.ErrHelperTimeout:
		return http.StatusGatewayTimeout
	case apps.ErrHelperFailed:
		switch e.Helper {
		case apps.CodeManifest, apps.CodeNotSupported, apps.CodeBadID, apps.CodeCustomApp, apps.CodeNotVerified, apps.CodeChecksum:
			return http.StatusUnprocessableEntity
		case apps.CodeAlreadyInstalled:
			return http.StatusConflict
		case apps.CodeNotInstalled:
			return http.StatusNotFound
		}
		return http.StatusBadGateway
	}
	return http.StatusInternalServerError
}

// writeAppsError answers a refusal with its text and its stable codes. The
// helper's code is helper_code, what it printed is output, what is missing is
// missing, and the findings of a refused file are findings.
func writeAppsError(w http.ResponseWriter, err error) {
	var e *apps.Error
	if !errors.As(err, &e) {
		writeInternal(w)
		return
	}
	body := map[string]any{"error": e.Msg, "code": e.Code}
	// The dashboard's request layer keeps only code and args of an error, so
	// what it shows (the helper's code, what the command printed, what is
	// missing) is in args as well as at the top.
	args := map[string]string{}
	for k, v := range e.Args {
		args[k] = v
	}
	if e.Helper != "" {
		body["helper_code"] = e.Helper
		args["helper_code"] = e.Helper
	}
	if e.Output != "" {
		body["output"] = e.Output
		args["output"] = e.Output
	}
	if len(e.Missing) > 0 {
		body["missing"] = e.Missing
		args["missing"] = strings.Join(e.Missing, ",")
	}
	if len(args) > 0 {
		body["args"] = args
	}
	if e.Check != nil {
		body["findings"] = e.Check.Findings
		body["summary"] = e.Check.Summary
	}
	writeJSONBody(w, appsStatus(err), body)
}

// appsRefreshHandler serves POST /api/apps/refresh: the helper looks at the
// daemon and the apps again, and the answer is the new overview.
func appsRefreshHandler(n AppsNodes, policy AppsPolicyStore, cat StoreAppCatalog) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := appsManager(w, r, n)
		if !ok {
			return
		}
		if _, err := m.RefreshStatus(r.Context(), storeActor(r)); err != nil {
			writeAppsError(w, err)
			return
		}
		ov := enrichAppsOverview(r.Context(), appsNode(r), m.Overview(r.Context()), policy, cat)
		writeJSONBody(w, http.StatusOK, ov)
	}
}

// appsRuntimeInstallHandler serves POST /api/apps/runtime/install.
func appsRuntimeInstallHandler(n AppsNodes) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := appsManager(w, r, n)
		if !ok {
			return
		}
		out, err := m.InstallRuntime(r.Context(), storeActor(r))
		if err != nil {
			writeAppsError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

type customBody struct {
	Name    string `json:"name"`
	Compose string `json:"compose"`
}

func readCustomBody(w http.ResponseWriter, r *http.Request) (customBody, bool) {
	var b customBody
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCustomBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		writeJSONErrorCode(w, http.StatusBadRequest, "the request body is not valid JSON or is too large", codeInvalidJSON)
		return b, false
	}
	return b, true
}

// appsCheckHandler serves POST /api/apps/custom/check with {"name", "compose"}:
// what the file asks for and what refuses it. It changes nothing, so it needs
// no proof of the password.
func appsCheckHandler(n AppsNodes) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := appsManager(w, r, n)
		if !ok {
			return
		}
		b, ok := readCustomBody(w, r)
		if !ok {
			return
		}
		c := m.CheckCustom(b.Name, b.Compose)
		writeJSONBody(w, http.StatusOK, map[string]any{"ok": c.OK(), "id": c.ID, "findings": c.Findings, "summary": c.Summary})
	}
}

// appsCustomInstallWithBind serves POST /api/apps/custom with {"name",
// "compose"}: it installs the administrator's own file, applying the default
// host bind address when bind is set. It waits for the helper (an image can
// take minutes to pull).
func appsCustomInstallWithBind(n AppsNodes, bind AppsBindControl) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := appsManager(w, r, n)
		if !ok {
			return
		}
		b, ok := readCustomBody(w, r)
		if !ok {
			return
		}
		compose := b.Compose
		if bind != nil {
			if addr := bind.DefaultAppBindAddress(r.Context()); addr != "" {
				if updated, err := apps.ApplyDefaultBindAddress(compose, addr); err == nil {
					compose = updated
				}
			}
		}
		out, err := m.InstallCustom(r.Context(), storeActor(r), b.Name, compose)
		if err != nil {
			writeAppsError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

// appsControlHandler serves POST /api/apps/{id}/start, stop and restart.
func appsControlHandler(n AppsNodes, op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := appsManager(w, r, n)
		if !ok {
			return
		}
		var (
			out apps.Outcome
			err error
		)
		id := r.PathValue("id")
		switch op {
		case apps.OpStart:
			out, err = m.Start(r.Context(), storeActor(r), id)
		case apps.OpStop:
			out, err = m.Stop(r.Context(), storeActor(r), id)
		case apps.OpRollback:
			out, err = m.Rollback(r.Context(), storeActor(r), id)
		default:
			out, err = m.Restart(r.Context(), storeActor(r), id)
		}
		if err != nil {
			writeAppsError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}

// appsRemoveHandler serves DELETE /api/apps/{id}. The data is kept unless
// delete_data=true, and deleting it needs confirm=<the app's id>, the typed
// name the dashboard asks for (docs/apps.md): a script cannot delete data by
// accident.
func appsRemoveHandler(n AppsNodes, policy AppsPolicyStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := appsManager(w, r, n)
		if !ok {
			return
		}
		del := false
		if v := r.URL.Query().Get("delete_data"); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				writeJSONErrorCode(w, http.StatusBadRequest, "delete_data must be true or false", codeInvalidJSON)
				return
			}
			del = b
		}
		id := r.PathValue("id")
		if del && r.URL.Query().Get("confirm") != id {
			writeJSONBody(w, http.StatusBadRequest, map[string]any{"error": "deleting the data needs confirm=<the name of the app>", "code": "confirm_required"})
			return
		}
		out, err := m.Remove(r.Context(), storeActor(r), id, del)
		if err != nil {
			writeAppsError(w, err)
			return
		}
		if del && policy != nil {
			_ = policy.SetUpdateConfirm(r.Context(), appsNode(r), id, nil)
		}
		writeJSONBody(w, http.StatusOK, out)
	}
}
