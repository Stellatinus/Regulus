package hub

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/update"
)

// A version the local policy forbids is refused before it is downloaded, with
// a code of its own that the page can translate (#378).
func TestUpdatesAPIRefusesWhatThePolicyForbidsBeforeDownloading(t *testing.T) {
	t.Parallel()
	rs := newReleaseServer(t, "0.2.0-alpha.1")
	policy := filepath.Join(t.TempDir(), "update-policy.yaml")
	if err := os.WriteFile(policy, []byte("max_channel: stable\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newUpdateHub(t, "0.1.0", rs, func(c *config.Config) { c.Updates.Apply = true })
	h.updatePolicyFile = policy
	admin := newAPI(t, h, auth.RoleAdmin)
	if rec := admin.do("PUT", "/api/updates/settings", map[string]string{"mode": "download", "channel": "alpha"}); rec.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	admin.do("POST", "/api/updates/check", struct{}{})
	st := decodeStatus(t, admin.do("GET", "/api/updates", nil))
	if st.PolicyRefusal == nil || st.PolicyRefusal.Code != update.ApplyPolicyChannel || st.PolicyRefusal.Version != "0.2.0-alpha.1" {
		t.Fatalf("status policy_refusal = %+v", st.PolicyRefusal)
	}
	rec := admin.do("POST", "/api/updates/download", struct{}{})
	var refused struct {
		Code string         `json:"code"`
		Args map[string]any `json:"args"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &refused)
	if rec.Code != http.StatusConflict || refused.Code != "update_policy_channel" || refused.Args["max"] != "stable" || refused.Args["channel"] != "alpha" {
		t.Fatalf("download: %d %s", rec.Code, rec.Body)
	}
	if st := decodeStatus(t, admin.do("GET", "/api/updates", nil)); st.Staged != nil || st.Downloading {
		t.Errorf("something was downloaded: %+v", st)
	}
}
