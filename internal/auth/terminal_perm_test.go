package auth

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

// terminal.open (the SSH terminal) is an ordinary permission of the catalogue,
// given by the built-in admin role and by no other. The built-in roles live in
// the code, so an account that existed before this version gets it with the
// new binary and no migration: the test starts the service on a database that
// has accounts written by an older release (rows with a role name and nothing
// else about roles).
func TestTerminalOpenIsForAdminsAndComesWithTheUpgrade(t *testing.T) {
	t.Parallel()
	db := storagetest.Open(t, t.TempDir())
	t.Cleanup(func() { _ = db.Close() })
	hash, err := HashPassword(goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"admin", "operator", "viewer"} {
		if _, err := db.Exec(`INSERT INTO users (username, password_hash, role, created_at) VALUES (?, ?, ?, '2026-01-01T00:00:00Z')`, "old-"+role, hash, role); err != nil {
			t.Fatal(err)
		}
	}
	s, err := New(context.Background(), db, slog.New(slog.NewTextHandler(io.Discard, nil)), WithSecret(testSecret))
	if err != nil {
		t.Fatal(err)
	}
	for role, want := range map[string]bool{"admin": true, "operator": false, "viewer": false} {
		_, token, _, err := s.Login(context.Background(), "1.1.1.1", "old-"+role, goodPassword)
		if err != nil {
			t.Fatal(err)
		}
		u, err := s.Authenticate(context.Background(), token)
		if err != nil {
			t.Fatal(err)
		}
		if got := u.Can(PermTerminalOpen); got != want {
			t.Errorf("an existing %s: terminal.open = %v, want %v", role, got, want)
		}
	}
	found := false
	for _, p := range Permissions() {
		found = found || p.ID == "terminal.open"
	}
	if !found {
		t.Error("terminal.open is not in the catalogue")
	}
	// A custom role can be given it, by someone who has it.
	_, adminToken, _, _ := s.Login(context.Background(), "1.1.1.1", "old-admin", goodPassword)
	admin, _ := s.Authenticate(context.Background(), adminToken)
	if _, err := s.CreateRole(context.Background(), admin, "shell", "", []string{PermServersRead, PermTerminalOpen}); err != nil {
		t.Errorf("a custom role with terminal.open: %v", err)
	}
	// And an operator, who does not have it, cannot hand it out.
	_, opToken, _, _ := s.Login(context.Background(), "1.1.1.1", "old-operator", goodPassword)
	op, _ := s.Authenticate(context.Background(), opToken)
	if _, err := s.CreateRole(context.Background(), op, "shell2", "", []string{PermTerminalOpen}); err == nil {
		t.Error("an operator gave a role a permission it does not have")
	}
}

func TestSecretBoxSealsPerPurposeAndPerOwner(t *testing.T) {
	t.Parallel()
	a, err := NewSecretBox(testSecret, "purpose a")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewSecretBox(testSecret, "purpose b")
	sealed, err := a.Seal([]byte("secret"), []byte("owner 1"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := a.Open(sealed, []byte("owner 1")); err != nil || string(got) != "secret" {
		t.Errorf("open = %q, %v", got, err)
	}
	if _, err := a.Open(sealed, []byte("owner 2")); err == nil {
		t.Error("a value opened for another owner")
	}
	if _, err := b.Open(sealed, []byte("owner 1")); err == nil {
		t.Error("a value opened for another purpose")
	}
	if _, err := NewSecretBox(nil, "x"); err == nil {
		t.Error("a box without a secret")
	}
	if _, err := NewSecretBox(testSecret, ""); err == nil {
		t.Error("a box without a purpose")
	}
}
