package apps

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/CodexCircle/Regulus/internal/storage/storagetest"
)

func TestAppTokenHashIsUnique(t *testing.T) {
	ctx := context.Background()
	db := storagetest.Open(t, t.TempDir())
	const q = `INSERT INTO app_tokens (app_id, node_id, token_hash, created_at) VALUES (?, 'n', 'same', 'now')`
	if _, err := db.ExecContext(ctx, q, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, q, "b"); err == nil {
		t.Fatal("two tokens with one hash must be refused")
	}
}

func TestWriteAppCredentialsFilesDoesNotFollowLinks(t *testing.T) {
	root := t.TempDir()
	victim := filepath.Join(root, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	unchanged := func() {
		t.Helper()
		if b, err := os.ReadFile(victim); err != nil || string(b) != "keep" {
			t.Fatalf("victim changed: %q %v", b, err)
		}
	}

	// Links planted where the files and the old temporary names go.
	dir := filepath.Join(root, "creds")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"token", "token.tmp", "hub-ca.crt.tmp"} {
		if err := os.Symlink(victim, filepath.Join(dir, n)); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}
	for _, tok := range []string{"first", "second"} { // the second replaces a 0400 file
		if err := WriteAppCredentialsFiles(dir, tok, []byte("CA")); err != nil {
			t.Fatal(err)
		}
		unchanged()
		p := filepath.Join(dir, "token")
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o400 {
			t.Fatalf("token file: %v %v", fi, err)
		}
		if b, err := os.ReadFile(p); err != nil || string(b) != tok+"\n" {
			t.Fatalf("token = %q %v", b, err)
		}
	}

	// A directory that is a link is refused.
	target := filepath.Join(root, "elsewhere")
	if err := os.Mkdir(target, 0o750); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := WriteAppCredentialsFiles(link, "t", []byte("CA")); err == nil {
		t.Fatal("a symlinked directory must be refused")
	}
	if e, _ := os.ReadDir(target); len(e) != 0 {
		t.Fatalf("wrote through the link: %v", e)
	}
}
