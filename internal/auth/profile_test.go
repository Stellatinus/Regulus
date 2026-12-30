package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func jpegOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestProfileOfOneself(t *testing.T) {
	t.Parallel()
	s := newService(t)
	ctx := context.Background()
	admin, _ := setup(t, s)

	// A new account has an empty profile.
	if p, err := s.Profile(ctx, admin); err != nil || p != (Profile{}) {
		t.Fatalf("empty profile = %+v, %v", p, err)
	}
	p, err := s.UpdateProfile(ctx, admin, admin, ProfileChange{FirstName: ptr("  Ada "), LastName: ptr("Lovelace"), Email: ptr("ada@example.org")})
	if err != nil || p.FirstName != "Ada" || p.LastName != "Lovelace" || p.Email != "ada@example.org" {
		t.Fatalf("saved = %+v, %v", p, err)
	}
	// A field left out stays; an empty one clears it.
	p, err = s.UpdateProfile(ctx, admin, admin, ProfileChange{Email: ptr("")})
	if err != nil || p.FirstName != "Ada" || p.Email != "" {
		t.Fatalf("partial change = %+v, %v", p, err)
	}

	p, err = s.UpdateProfile(ctx, admin, admin, ProfileChange{Timezone: ptr("Europe/Rome"), QuietStart: ptr("22:00"), QuietEnd: ptr("06:00")})
	if err != nil || p.Timezone != "Europe/Rome" || p.QuietStart != "22:00" || p.QuietEnd != "06:00" {
		t.Fatalf("timezone save = %+v, %v", p, err)
	}

	for name, c := range map[string]ProfileChange{
		"a name that is too long": {FirstName: ptr(strings.Repeat("a", MaxNameRunes+1))},
		"a control character":     {LastName: ptr("Love\x00lace")},
		"no at sign":              {Email: ptr("ada.example.org")},
		"a display name":          {Email: ptr("Ada <ada@example.org>")},
		"no domain dot":           {Email: ptr("ada@localhost")},
		"invalid timezone":        {Timezone: ptr("Mars/Olympus")},
		"local timezone refused":  {Timezone: ptr("Local")},
		"same quiet hours":        {QuietStart: ptr("22:00"), QuietEnd: ptr("22:00")},
		"half quiet hours":        {QuietStart: ptr("22:00"), QuietEnd: ptr("")},
		"malformed quiet hours":   {QuietStart: ptr("25:00"), QuietEnd: ptr("06:00")},
	} {
		if _, err := s.UpdateProfile(ctx, admin, admin, c); !isInputError(err) {
			t.Errorf("%s: err = %v, want an input error", name, err)
		}
	}

	// The audit log says which fields changed, never their values.
	entries, _ := s.Audit(ctx, 20)
	var found bool
	for _, e := range entries {
		if e.Event == EventProfileChanged {
			found = true
			if strings.Contains(e.Detail, "ada@") || strings.Contains(e.Detail, "Ada") {
				t.Errorf("the audit detail carries a value: %q", e.Detail)
			}
		}
	}
	if !found {
		t.Error("no user_profile_changed entry")
	}
}

func TestProfileOfAnotherNeedsTheRight(t *testing.T) {
	t.Parallel()
	s := newService(t)
	ctx := context.Background()
	admin, _ := setup(t, s)
	other := addUser(t, s, admin, "gina", RoleViewer)

	// Without users.manage: refused. With it: allowed for names, not for the picture.
	if _, err := s.UpdateProfile(ctx, other, admin, ProfileChange{FirstName: ptr("X")}); !errors.Is(err, ErrForbidden) {
		t.Errorf("a viewer changing the admin: err = %v", err)
	}
	manager := admin
	manager.Permissions = []string{PermUsersManage}
	if _, err := s.UpdateProfile(ctx, manager, other, ProfileChange{FirstName: ptr("Gina")}); err != nil {
		t.Errorf("users.manage changing gina: %v", err)
	}
	if _, _, err := s.Picture(ctx, other, admin); !errors.Is(err, ErrForbidden) {
		t.Errorf("a viewer reading the admin's picture: err = %v", err)
	}
	if err := s.RemovePicture(ctx, other, admin); !errors.Is(err, ErrForbidden) {
		t.Errorf("a viewer removing the admin's picture: err = %v", err)
	}
}

func TestPictureIsChecked(t *testing.T) {
	t.Parallel()
	s := newService(t)
	ctx := context.Background()
	admin, _ := setup(t, s)

	if _, _, err := s.Picture(ctx, admin, admin); !errors.Is(err, ErrNoPicture) {
		t.Fatalf("no picture yet: err = %v", err)
	}
	for name, data := range map[string][]byte{
		"a PNG":  pngOf(t, 64, 64),
		"a JPEG": jpegOf(t, 64, 48),
	} {
		p, err := s.SetPicture(ctx, admin, data)
		if err != nil || !p.HasPicture {
			t.Fatalf("%s: %+v, %v", name, p, err)
		}
		got, kind, err := s.Picture(ctx, admin, admin)
		if err != nil || !bytes.Equal(got, data) || (kind != "image/png" && kind != "image/jpeg") {
			t.Fatalf("%s read back: %v %s", name, err, kind)
		}
	}

	big := pngOf(t, 64, 64)
	big = append(big, bytes.Repeat([]byte{0}, MaxPictureBytes)...)
	for name, data := range map[string][]byte{
		"empty":             nil,
		"an SVG":            []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"a page":            []byte("<html><body>hi</body></html>"),
		"a truncated PNG":   pngOf(t, 64, 64)[:40],
		"too large a file":  big,
		"too wide an image": pngOf(t, MaxPictureSide+1, 20),
		"too small":         pngOf(t, 4, 4),
	} {
		if _, err := s.SetPicture(ctx, admin, data); !isInputError(err) {
			t.Errorf("%s: err = %v, want an input error", name, err)
		}
	}
	// Refused pictures left the good one in place.
	if _, _, err := s.Picture(ctx, admin, admin); err != nil {
		t.Errorf("the picture is gone: %v", err)
	}

	if err := s.RemovePicture(ctx, admin, admin); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Picture(ctx, admin, admin); !errors.Is(err, ErrNoPicture) {
		t.Errorf("after removing: err = %v", err)
	}
	// Removing again is not an error and writes nothing new.
	if err := s.RemovePicture(ctx, admin, admin); err != nil {
		t.Errorf("remove twice: %v", err)
	}
}

func TestProfileOverHTTP(t *testing.T) {
	t.Parallel()
	s := newService(t)
	admin, _ := setup(t, s)
	addUser(t, s, admin, "gina", RoleViewer)
	c := newClient(t, s)

	loginAs(t, c, "gina", otherPassword)
	if rec := c.do("PATCH", "/api/account/profile", map[string]any{"first_name": "Gina", "email": "gina@example.org"}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"first_name":"Gina"`) {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do("GET", "/api/account/profile", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"email":"gina@example.org"`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do("PATCH", "/api/account/profile", map[string]any{"email": "nope"}); rec.Code != http.StatusBadRequest || codeOf(t, rec) != "profile_email_invalid" {
		t.Errorf("bad email: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do("GET", "/api/account/picture", nil); rec.Code != http.StatusNotFound {
		t.Errorf("no picture: %d", rec.Code)
	}
	b64 := base64.StdEncoding.EncodeToString(pngOf(t, 32, 32))
	if rec := c.do("PUT", "/api/account/picture", map[string]string{"data": b64}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"has_picture":true`) {
		t.Fatalf("put picture: %d %s", rec.Code, rec.Body)
	}
	rec := c.do("GET", "/api/account/picture", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("serve picture: %d %v", rec.Code, rec.Header())
	}
	if rec := c.do("PUT", "/api/account/picture", map[string]string{"data": "not base64!"}); rec.Code != http.StatusBadRequest {
		t.Errorf("bad base64: %d", rec.Code)
	}
	huge := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 400<<10))
	if rec := c.do("PUT", "/api/account/picture", map[string]string{"data": huge}); rec.Code != http.StatusBadRequest || codeOf(t, rec) != "picture_too_large" {
		t.Errorf("too large body: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do("DELETE", "/api/account/picture", struct{}{}); rec.Code != http.StatusNoContent {
		t.Errorf("delete picture: %d", rec.Code)
	}

	// A viewer cannot read or change another account's profile.
	for _, r := range []struct{ method, path string }{{"GET", "/api/users/admin/profile"}, {"PATCH", "/api/users/admin/profile"}, {"GET", "/api/users/admin/picture"}, {"DELETE", "/api/users/admin/picture"}} {
		if rec := c.do(r.method, r.path, map[string]any{}); rec.Code != http.StatusForbidden {
			t.Errorf("viewer %s %s: %d, want 403", r.method, r.path, rec.Code)
		}
	}
	// An administrator can, and the account's picture goes with the account.
	loginAs(t, c, "admin", goodPassword)
	if rec := c.do("PATCH", "/api/users/gina/profile", map[string]any{"last_name": "Rossi"}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"last_name":"Rossi"`) {
		t.Errorf("admin patches gina: %d %s", rec.Code, rec.Body)
	}
	// The Accounts table gets the names, the email and the picture flag in the
	// one list (#900), not once for each account.
	rec = c.do("GET", "/api/users", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list users: %d %s", rec.Code, rec.Body)
	}
	var listed []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	var gina map[string]any
	for _, u := range listed {
		if u["username"] == "gina" {
			gina = u
		}
	}
	if gina == nil || gina["first_name"] != "Gina" || gina["last_name"] != "Rossi" || gina["email"] != "gina@example.org" || gina["has_picture"] != false {
		t.Errorf("gina in the list: %v", gina)
	}
	if rec := c.do("GET", "/api/users/nobody/profile", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown user: %d", rec.Code)
	}
}

func TestChangingTheOwnEmailNeedsAProof(t *testing.T) {
	t.Parallel()
	s := newService(t)
	now := clockAt(s)
	admin, _ := setup(t, s)
	addUser(t, s, admin, "gina", RoleViewer)
	c := newClient(t, s)
	loginAs(t, c, "gina", otherPassword)

	// Right after the login, which is a proof, the email can change.
	if rec := c.do("PATCH", "/api/account/profile", map[string]any{"email": "gina@example.org"}); rec.Code != http.StatusOK {
		t.Fatalf("right after the login: %d %s", rec.Code, rec.Body)
	}
	*now = now.Add(StepUpWindow + time.Second)
	// Later, the names still change with no proof, the same email too, a new one does not.
	if rec := c.do("PATCH", "/api/account/profile", map[string]any{"first_name": "Gina"}); rec.Code != http.StatusOK {
		t.Errorf("a name: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do("PATCH", "/api/account/profile", map[string]any{"email": "gina@example.org"}); rec.Code != http.StatusOK {
		t.Errorf("the same email: %d", rec.Code)
	}
	rec := c.do("PATCH", "/api/account/profile", map[string]any{"email": "other@example.org"})
	if rec.Code != http.StatusForbidden || codeOf(t, rec) != ReauthRequiredCode {
		t.Errorf("a new email without a proof: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do("POST", "/api/account/reauth", map[string]string{"password": otherPassword}); rec.Code != http.StatusOK {
		t.Fatalf("reauth: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do("PATCH", "/api/account/profile", map[string]any{"email": "other@example.org"}); rec.Code != http.StatusOK {
		t.Errorf("a new email after the proof: %d %s", rec.Code, rec.Body)
	}
}

func TestLoginRecordsBrowserTimezoneAndEffectiveTimezone(t *testing.T) {
	t.Parallel()
	s := newService(t)
	ctx := context.Background()
	admin, _, _, err := s.Setup(ctx, s.SetupToken(), "admin", otherPassword)
	if err != nil {
		t.Fatal(err)
	}
	c := newClient(t, s)

	// Login with X-Regulus-Timezone sets browser_timezone automatically.
	reqBody := `{"username":"admin","password":"` + otherPassword + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Regulus-Timezone", "Europe/Rome")
	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}

	p, err := s.Profile(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if p.BrowserTimezone != "Europe/Rome" {
		t.Fatalf("browser_timezone = %q, want Europe/Rome", p.BrowserTimezone)
	}
	if got := p.EffectiveTimezone("UTC"); got != "Europe/Rome" {
		t.Fatalf("EffectiveTimezone = %q, want Europe/Rome", got)
	}

	// Logging in from another country updates browser_timezone automatically.
	req2 := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(reqBody))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("X-Regulus-Timezone", "Asia/Tokyo")
	rec2 := httptest.NewRecorder()
	c.handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("second login: %d %s", rec2.Code, rec2.Body)
	}
	p, _ = s.Profile(ctx, admin)
	if p.BrowserTimezone != "Asia/Tokyo" || p.EffectiveTimezone("UTC") != "Asia/Tokyo" {
		t.Fatalf("after travel: %+v", p)
	}

	// An explicit timezone overrides browser_timezone.
	p, err = s.UpdateProfile(ctx, admin, admin, ProfileChange{Timezone: ptr("America/New_York"), QuietStart: ptr("22:00"), QuietEnd: ptr("06:00")})
	if err != nil {
		t.Fatal(err)
	}
	if got := p.EffectiveTimezone("UTC"); got != "America/New_York" {
		t.Fatalf("explicit EffectiveTimezone = %q, want America/New_York", got)
	}
	qp, err := s.QuietProfiles(ctx)
	if err != nil || len(qp) != 1 || qp[0].Timezone != "America/New_York" {
		t.Fatalf("QuietProfiles = %+v, %v", qp, err)
	}
}
