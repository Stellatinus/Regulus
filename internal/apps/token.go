package apps

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// AppIdentity identifies the app and node bound to a per-app token (#1103).
type AppIdentity struct {
	AppID  string
	NodeID string
}

// TokenStore issues, verifies, and revokes per-app API tokens (#1103, #731).
// Plaintext tokens are returned once at issue and stored only as SHA-256 hashes
// (SEC-6). Every write is recorded for replication in its own transaction
// (NODE-6).
type TokenStore struct {
	write    *sql.DB
	read     *sql.DB
	now      func() time.Time
	onChange func(AppIdentity)
}

// OnChange sets the function called after a token is issued or revoked, so
// that what was kept for the old token can be dropped. Set it before use.
func (s *TokenStore) OnChange(f func(AppIdentity)) { s.onChange = f }

// NewTokenStore creates a TokenStore backed by write and read DB pools.
func NewTokenStore(write, read *sql.DB) *TokenStore {
	if read == nil {
		read = write
	}
	return &TokenStore{write: write, read: read, now: time.Now}
}

func hashAppToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// Issue creates (or replaces) a random 256-bit per-app token for (appID, nodeID)
// and returns the plaintext token once.
func (s *TokenStore) Issue(ctx context.Context, appID, nodeID string) (string, error) {
	if appID == "" || nodeID == "" {
		return "", errors.New("app_id and node_id are required")
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate app token: %w", err)
	}
	plain := "rgl_app_" + base64.RawURLEncoding.EncodeToString(buf)
	hash := hashAppToken(plain)
	now := s.now().UTC()

	if err := s.change(ctx, now, appID, nodeID,
		`INSERT INTO app_tokens (app_id, node_id, token_hash, created_at, revoked_at)
		 VALUES (?, ?, ?, ?, '')
		 ON CONFLICT (app_id, node_id) DO UPDATE
		 SET token_hash = excluded.token_hash, created_at = excluded.created_at, revoked_at = ''`,
		appID, nodeID, hash, now.Format(time.RFC3339Nano)); err != nil {
		return "", fmt.Errorf("store app token: %w", err)
	}
	return plain, nil
}

// change runs one write on the row of (appID, nodeID) and records the row for
// replication in the same transaction.
func (s *TokenStore) change(ctx context.Context, now time.Time, appID, nodeID, query string, args ...any) error {
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "app_tokens",
		map[string]any{"app_id": appID, "node_id": nodeID}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if s.onChange != nil {
		s.onChange(AppIdentity{AppID: appID, NodeID: nodeID})
	}
	return nil
}

// Verify checks a bearer token in constant time and returns its bound
// AppIdentity. The token of a revoked node is refused.
func (s *TokenStore) Verify(ctx context.Context, bearer string) (AppIdentity, bool) {
	if bearer == "" {
		return AppIdentity{}, false
	}
	wantHash := hashAppToken(bearer)
	var appID, nodeID, storedHash, revokedAt string
	err := s.read.QueryRowContext(ctx,
		`SELECT app_id, node_id, token_hash, revoked_at FROM app_tokens t WHERE token_hash = ?
		 AND NOT EXISTS (SELECT 1 FROM agents a WHERE a.id = t.node_id AND a.revoked_at IS NOT NULL)`, wantHash).
		Scan(&appID, &nodeID, &storedHash, &revokedAt)
	if err != nil || revokedAt != "" {
		return AppIdentity{}, false
	}
	if subtle.ConstantTimeCompare([]byte(wantHash), []byte(storedHash)) != 1 {
		return AppIdentity{}, false
	}
	return AppIdentity{AppID: appID, NodeID: nodeID}, true
}

// Revoke marks the token for (appID, nodeID) as revoked.
func (s *TokenStore) Revoke(ctx context.Context, appID, nodeID string) error {
	now := s.now().UTC()
	return s.change(ctx, now, appID, nodeID,
		`UPDATE app_tokens SET revoked_at = ? WHERE app_id = ? AND node_id = ?`,
		now.Format(time.RFC3339Nano), appID, nodeID)
}

// WriteAppCredentialsFiles writes the per-app token (mode 0400) and hub CA
// certificate (mode 0444) into the app's read-only credentials directory
// (SEC-3, SEC-6). A directory that is a symbolic link is refused, and no link
// inside it is followed: each file is written to a new temporary file and
// renamed over the old one, so a reader never finds it missing or half written.
func WriteAppCredentialsFiles(dir, token string, caCertPEM []byte) error {
	if dir == "" || token == "" || len(caCertPEM) == 0 {
		return errors.New("dir, token, and caCertPEM are required")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create credentials dir: %w", err)
	}
	if fi, err := os.Lstat(dir); err != nil {
		return fmt.Errorf("check credentials dir: %w", err)
	} else if !fi.IsDir() {
		return errors.New("the credentials directory must be a directory, not a link")
	}
	if err := writeReadOnlyFile(filepath.Join(dir, "token"), []byte(token+"\n"), 0o400); err != nil {
		return err
	}
	if err := writeReadOnlyFile(filepath.Join(dir, "hub-ca.crt"), caCertPEM, 0o444); err != nil {
		return err
	}
	return nil
}

func writeReadOnlyFile(path string, data []byte, mode os.FileMode) (err error) {
	name := filepath.Base(path)
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	tmp := path + "." + hex.EncodeToString(suffix) + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, mode)
	if err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			err = fmt.Errorf("write %s: %w", name, err)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Chmod(mode); err != nil { // the umask may have narrowed it
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
