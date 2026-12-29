package hub

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestAccountPreferencesRoundTripAndBounds(t *testing.T) {
	t.Parallel()
	h := startHub(t)
	handler := NewHandler(Deps{UI: fstest.MapFS{}, Preferences: h, Auth: h.auth})

	do := func(cookie *http.Cookie, method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var raw string
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			raw = string(b)
		}
		r := httptest.NewRequest(method, path, strings.NewReader(raw))
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec
	}

	// Setup alice (admin) and bob (viewer).
	rec := do(nil, "POST", "/api/auth/setup", map[string]any{
		"username":    "alice",
		"password":    "correct horse battery",
		"setup_token": h.auth.SetupToken(),
	})
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) == 0 {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body.String())
	}
	aliceCookie := rec.Result().Cookies()[0]

	if rec := do(aliceCookie, "POST", "/api/account/reauth", map[string]string{"password": "correct horse battery"}); rec.Code != http.StatusOK {
		t.Fatalf("reauth alice: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(aliceCookie, "POST", "/api/users", map[string]string{
		"username": "bob",
		"password": "another horse battery",
		"role":     "viewer",
	}); rec.Code != http.StatusCreated {
		t.Fatalf("create bob: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(nil, "POST", "/api/auth/login", map[string]any{
		"username": "bob",
		"password": "another horse battery",
	})
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) == 0 {
		t.Fatalf("login bob: %d %s", rec.Code, rec.Body.String())
	}
	bobCookie := rec.Result().Cookies()[0]

	// Initially null.
	rec = do(aliceCookie, "GET", "/api/account/preferences", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET initial = %d: %s", rec.Code, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"preferences":null`)) {
		t.Fatalf("expected null preferences, got %s", rec.Body.String())
	}

	// Non-object is refused.
	if rec := do(aliceCookie, "PUT", "/api/account/preferences", map[string]any{"preferences": "bad"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT non-object = %d, want 400", rec.Code)
	}

	// Oversized payload is refused (ENG-6).
	big := map[string]any{"preferences": map[string]any{"pad": strings.Repeat("a", maxPreferencesBytes)}}
	if rec := do(aliceCookie, "PUT", "/api/account/preferences", big); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("PUT oversized = %d, want 413", rec.Code)
	}

	// Save preferences for alice (including unknown future key for UPD-4).
	want := map[string]any{
		"theme":    "light",
		"language": "it",
		"style":    "obsidian",
		"density":  "compact",
		"node": map[string]any{
			"level":             "essentials",
			"loadAvg":           false,
			"essentials":        []string{"cpu", "mem"},
			"levelDefault":      "urgent",
			"loadAvgDefault":    true,
			"essentialsDefault": []string{"cpu"},
		},
		"lab": map[string]any{
			"welcomeMinSeconds": 3,
		},
		"future_key": "preserved",
	}
	if rec := do(aliceCookie, "PUT", "/api/account/preferences", map[string]any{"preferences": want}); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT alice = %d: %s", rec.Code, rec.Body.String())
	}

	// Alice reads them back.
	rec = do(aliceCookie, "GET", "/api/account/preferences", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET alice = %d: %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Preferences map[string]any `json:"preferences"`
		UpdatedAt   string         `json:"updated_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Preferences["theme"] != "light" || got.Preferences["language"] != "it" || got.Preferences["future_key"] != "preserved" || got.UpdatedAt == "" {
		t.Fatalf("unexpected alice preferences: %+v", got)
	}

	// Bob's preferences are isolated from Alice's.
	rec = do(bobCookie, "GET", "/api/account/preferences", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"preferences":null`)) {
		t.Fatalf("bob should have null preferences, got %d %s", rec.Code, rec.Body.String())
	}
}
