package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	testOrigin = "https://hub.example.com"
	testRPID   = "hub.example.com"
)

func passkeyService(t *testing.T) *Service {
	t.Helper()
	return newService(t, WithPublicURL(testOrigin, testRPID))
}

// addPasskey stores a passkey row without a ceremony: enough for the tests
// about the list, the policy and the counter.
func addPasskey(t *testing.T, s *Service, userID int64, id, name string) {
	t.Helper()
	err := s.store.insertPasskey(context.Background(), passkeyRow{
		id:         id,
		userID:     userID,
		name:       name,
		credential: []byte(`{"id":"` + id + `","publicKey":"AA","flags":{},"authenticator":{}}`),
		createdAt:  time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPasskeysAreOffWithoutAPublicURL(t *testing.T) {
	t.Parallel()
	s := newService(t)
	user, _ := setup(t, s)
	if s.PasskeysAvailable() {
		t.Fatal("passkeys must be off without public_url")
	}
	st, err := s.PasskeyStatus(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	if st.Available || st.Policy != PasskeyOff || len(st.Passkeys) != 0 {
		t.Fatalf("status = %+v, want off and empty", st)
	}
	if _, err := s.BeginPasskeyLogin(context.Background()); !errors.Is(err, ErrPasskeyUnavailable) {
		t.Fatalf("begin login without public_url: err = %v", err)
	}
	if err := s.SetPasskeyPolicy(context.Background(), user, PasskeyAdmins); !errors.Is(err, ErrPasskeyUnavailable) {
		t.Fatalf("policy without public_url: err = %v", err)
	}
}

func TestPasskeyStatusListsTheCredentials(t *testing.T) {
	t.Parallel()
	s := passkeyService(t)
	user, _ := setup(t, s)
	addPasskey(t, s, user.ID, "aaa", "My phone")

	st, err := s.PasskeyStatus(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Available || st.RPID != testRPID || st.Origin != testOrigin {
		t.Fatalf("status = %+v, want available on %s", st, testRPID)
	}
	if len(st.Passkeys) != 1 || st.Passkeys[0].Name != "My phone" || st.Passkeys[0].LastUsedAt != nil {
		t.Fatalf("passkeys = %+v", st.Passkeys)
	}
}

func TestPasskeyPolicyStoredAndReported(t *testing.T) {
	t.Parallel()
	s := passkeyService(t)
	user, _ := setup(t, s)
	ctx := context.Background()
	if err := s.SetPasskeyPolicy(ctx, user, PasskeyAdmins); err != nil {
		t.Fatal(err)
	}
	if s.PasskeyPolicy() != PasskeyAdmins {
		t.Fatalf("policy = %q", s.PasskeyPolicy())
	}
	if !s.passkeyRequired(ctx, user) {
		t.Fatal("an admin must be subject to the admins policy")
	}
	st, err := s.PasskeyStatus(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if !st.RequiresPasskey {
		t.Fatalf("status = %+v, want requires_passkey", st)
	}
	if err := s.SetPasskeyPolicy(ctx, user, PasskeyPolicy("everyone")); err == nil {
		t.Fatal("an unknown policy must be refused")
	}
}

func TestPasswordLoginRefusedWhenAPasskeyIsRequired(t *testing.T) {
	t.Parallel()
	s := passkeyService(t)
	user, _ := setup(t, s)
	ctx := context.Background()
	if err := s.SetPasskeyPolicy(ctx, user, PasskeyAdmins); err != nil {
		t.Fatal(err)
	}
	// Without a passkey the password still works, or the admin would be
	// locked out before adding one.
	if _, _, _, err := s.Login(ctx, "192.0.2.1", "admin", goodPassword); err != nil {
		t.Fatalf("password login without a passkey: %v", err)
	}
	addPasskey(t, s, user.ID, "aaa", "My phone")
	if _, _, _, err := s.Login(ctx, "192.0.2.1", "admin", goodPassword); !errors.Is(err, ErrPasskeyRequired) {
		t.Fatalf("password login with a passkey: err = %v, want ErrPasskeyRequired", err)
	}
}

func TestLastPasskeyOfAnAdminCannotBeRemoved(t *testing.T) {
	t.Parallel()
	s := passkeyService(t)
	user, _ := setup(t, s)
	ctx := context.Background()
	if err := s.SetPasskeyPolicy(ctx, user, PasskeyAdmins); err != nil {
		t.Fatal(err)
	}
	addPasskey(t, s, user.ID, "aaa", "My phone")
	if err := s.RemovePasskey(ctx, user, "aaa"); !errors.Is(err, ErrLastPasskey) {
		t.Fatalf("remove the last passkey: err = %v, want ErrLastPasskey", err)
	}
	addPasskey(t, s, user.ID, "bbb", "Security key")
	if err := s.RemovePasskey(ctx, user, "aaa"); err != nil {
		t.Fatalf("remove one of two: %v", err)
	}
	if err := s.RemovePasskey(ctx, user, "bbb"); !errors.Is(err, ErrLastPasskey) {
		t.Fatalf("remove the last one: err = %v", err)
	}
	if err := s.RemovePasskey(ctx, user, "nope"); !errors.Is(err, ErrPasskeyNotFound) {
		t.Fatalf("remove an unknown passkey: err = %v", err)
	}
}

func TestPasskeysCanBeRemovedWithoutThePolicy(t *testing.T) {
	t.Parallel()
	s := passkeyService(t)
	user, _ := setup(t, s)
	addPasskey(t, s, user.ID, "aaa", "My phone")
	if err := s.RemovePasskey(context.Background(), user, "aaa"); err != nil {
		t.Fatalf("remove the only passkey without a policy: %v", err)
	}
}

func TestPasskeyName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"  My phone  ", "My phone", false},
		{"", "", true},
		{"   ", "", true},
		{strings.Repeat("a", 65), "", true},
		{"bad\x00name", "", true},
	} {
		got, err := validatePasskeyName(tc.in)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("validatePasskeyName(%q) = %q, %v", tc.in, got, err)
		}
	}
}

func TestPasskeyHTTP(t *testing.T) {
	t.Parallel()
	s := passkeyService(t)
	c := newClient(t, s)
	user, _ := setup(t, s)
	addPasskey(t, s, user.ID, "aaa", "My phone")
	if rec := c.do("POST", "/api/auth/login", map[string]string{"username": "admin", "password": goodPassword}); rec.Code != 200 {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}

	var me struct {
		PasskeysAvailable bool `json:"passkeys_available"`
	}
	if rec := c.do("GET", "/api/auth/me", nil, func(r *http.Request) { r.Host = testRPID }); rec.Code != 200 {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	} else if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil || !me.PasskeysAvailable {
		t.Fatalf("me = %s", rec.Body)
	}

	rec := c.do("GET", "/api/account/passkeys", nil)
	if rec.Code != 200 {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	var st PasskeyStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || len(st.Passkeys) != 1 {
		t.Fatalf("status = %s", rec.Body)
	}

	// The start of a registration gives a challenge and a ceremony.
	rec = c.do("POST", "/api/account/passkeys/options", map[string]any{})
	if rec.Code != 200 {
		t.Fatalf("registration options: %d %s", rec.Code, rec.Body)
	}
	var creation PasskeyCreation
	if err := json.Unmarshal(rec.Body.Bytes(), &creation); err != nil || creation.Ceremony == "" || len(creation.PublicKey.Challenge) == 0 {
		t.Fatalf("creation = %s", rec.Body)
	}

	// The start of a sign-in needs no login.
	anon := newClient(t, s)
	rec = anon.do("POST", "/api/auth/passkey/options", map[string]any{})
	if rec.Code != 200 {
		t.Fatalf("sign-in options: %d %s", rec.Code, rec.Body)
	}

	// A password login for an account that must use a passkey says so.
	if err := s.SetPasskeyPolicy(context.Background(), user, PasskeyAdmins); err != nil {
		t.Fatal(err)
	}
	anon = newClient(t, s)
	rec = anon.do("POST", "/api/auth/login", map[string]string{"username": "admin", "password": goodPassword})
	if rec.Code != 403 || codeOf(t, rec) != "passkey_required" {
		t.Fatalf("login = %d %s, want 403 passkey_required", rec.Code, rec.Body)
	}
}
