// apps_automated.go serves the automated apps (#810): the hub reads a public
// GitHub repository (the browser cannot: the dashboard's CSP allows no outside
// host) and answers with its components and settings, then turns the person's
// values into a Compose file and checks it. Installing is the custom install
// of apps.go. See docs/apps.md, "Automated apps".

package hub

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CodexCircle/Regulus/internal/apps"
)

// AppsAnalyzer reads a repository. *apps.GitHub implements it.
type AppsAnalyzer interface {
	Analyze(ctx context.Context, url string) (*apps.Analysis, error)
}

// maxRenderBody bounds the request that renders a template: the template and
// the values around it.
const maxRenderBody = 2*apps.MaxManifest + 64<<10

func analyzeStatus(code string) int {
	switch code {
	case apps.ErrGitHubURL:
		return http.StatusBadRequest
	case apps.ErrGitHubNotFound:
		return http.StatusNotFound
	case apps.ErrGitHubRate:
		return http.StatusTooManyRequests
	case apps.ErrGitHubNoDocker, apps.ErrGitHubTooLarge, apps.ErrGitHubCompose, apps.ErrGitHubBadRender:
		return http.StatusUnprocessableEntity
	}
	return http.StatusBadGateway
}

func writeAnalyzeError(w http.ResponseWriter, err error) {
	var e *apps.AnalyzeError
	if !errors.As(err, &e) {
		writeInternal(w)
		return
	}
	writeJSONBody(w, analyzeStatus(e.Code), map[string]any{"error": e.Msg, "code": e.Code})
}

// appsAnalyzeHandler serves POST /api/apps/automated/analyze with {"url"}. It
// changes nothing on any machine, so it needs no proof of the password.
func appsAnalyzeHandler(src AppsAnalyzer) http.HandlerFunc {
	if src == nil {
		src = &apps.GitHub{}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			URL string `json:"url"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&b); err != nil {
			writeJSONErrorCode(w, http.StatusBadRequest, "the request body is not valid JSON or is too large", codeInvalidJSON)
			return
		}
		a, err := src.Analyze(r.Context(), b.URL)
		if err != nil {
			writeAnalyzeError(w, err)
			return
		}
		writeJSONBody(w, http.StatusOK, a)
	}
}

// AppsImageResolver reads one image from its registry. *apps.Registry
// implements it.
type AppsImageResolver interface {
	ResolveImage(ctx context.Context, image string) apps.ImageResolution
}

// appsImageHandler serves POST /api/apps/automated/image with {"image"}: an
// image the person typed is resolved to a digest the same way as the one of the
// repository (#1183). The answer is always 200 with the resolution, which says
// "not_resolved" and why when the registry cannot be read; nothing is written.
func appsImageHandler(res AppsImageResolver) http.HandlerFunc {
	if res == nil {
		res = &apps.Registry{}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Image string `json:"image"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&b); err != nil {
			writeJSONErrorCode(w, http.StatusBadRequest, "the request body is not valid JSON or is too large", codeInvalidJSON)
			return
		}
		writeJSONBody(w, http.StatusOK, res.ResolveImage(r.Context(), b.Image))
	}
}

type renderBody struct {
	Name     string            `json:"name"`
	Template string            `json:"template"`
	Values   map[string]string `json:"values"`
	Removed  []string          `json:"removed"`
	Extra    []apps.ExtraEnv   `json:"extra"`
	Source   string            `json:"source"`
	WebPort  int               `json:"web_port"`
	WebPath  string            `json:"web_path"`
}

// appsRenderHandler serves POST /api/apps/automated/render: the values go into
// the template and the file is checked as a custom app on the chosen server.
// The answer has the file and the findings; nothing is written.
func appsRenderHandler(n AppsNodes) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := appsManager(w, r, n)
		if !ok {
			return
		}
		var b renderBody
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRenderBody))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&b); err != nil {
			writeJSONErrorCode(w, http.StatusBadRequest, "the request body is not valid JSON or is too large", codeInvalidJSON)
			return
		}
		if !apps.ValidID(b.Name) {
			writeAppsError(w, &apps.Error{Code: apps.ErrBadName, Msg: "use 2 to 39 lowercase letters, digits, - or _ for the name of an app"})
			return
		}
		text, err := apps.RenderAutomated(apps.RenderInput{
			Name:     b.Name,
			Template: b.Template,
			Values:   b.Values,
			Removed:  b.Removed,
			Extra:    b.Extra,
			Source:   b.Source,
			WebPort:  b.WebPort,
			WebPath:  b.WebPath,
		})
		if err != nil {
			writeJSONBody(w, http.StatusUnprocessableEntity, map[string]any{"error": err.Error(), "code": apps.ErrGitHubBadRender})
			return
		}
		c := m.CheckAutomated(b.Name, text)
		writeJSONBody(w, http.StatusOK, map[string]any{"ok": c.OK(), "id": c.ID, "compose": text, "findings": c.Findings, "summary": c.Summary})
	}
}
