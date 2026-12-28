package hub

import (
	"encoding/json"
	"net/http"

	"github.com/CodexCircle/Regulus/internal/apps"
)

func appImportComposeHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Compose string `json:"compose"`
		Env     string `json:"env,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&req); err != nil {
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid JSON", codeInvalidJSON)
		return
	}
	plan, err := apps.ImportComposeStack(req.Compose, req.Env)
	if err != nil {
		writeJSONErrorCode(w, http.StatusBadRequest, err.Error(), "compose_parse_failed")
		return
	}
	writeJSONBody(w, http.StatusOK, plan)
}
