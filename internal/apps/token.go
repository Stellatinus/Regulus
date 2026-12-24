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
	"time"
)

// AppIdentity identifies the app and node bound to a per-app token (#1103).
type AppIdentity struct {
	AppID  string
	NodeID string
}

// TokenStore issues, verifies, and revokes per-app API tokens (#1103, #731).
// Plaintext tokens are returned once at issue and stored only as SHA-256 hashes
// (SEC-6).
type TokenStore struct {
	write *sql.DB
	read  *sql.DB
	now   func() time.Time
}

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
	nowStr := s.now().UTC().Format(time.RFC3339Nano)

	if _, err := s.write.ExecContext(ctx,
		`INSERT INTO app_tokens (app_id, node_id, token_hash, created_at, revoked_at)
		 VALUES (?, ?, ?, ?, '')
		 ON CONFLICT (app_id, node_id) DO UPDATE
		 SET token_hash = excluded.token_hash, created_at = excluded.created_at, revoked_at = ''`,
		appID, nodeID, hash, nowStr); err != nil {
		return "", fmt.Errorf("store app token: %w", err)
	}
	return plain, nil
}

// Verify checks a bearer token in constant time and returns its bound AppIdentity.
func (s *TokenStore) Verify(ctx context.Context, bearer string) (AppIdentity, bool) {
	if bearer == "" {
		return AppIdentity{}, false
	}
	wantHash := hashAppToken(bearer)
	var appID, nodeID, storedHash, revokedAt string
	err := s.read.QueryRowContext(ctx,
		`SELECT app_id, node_id, token_hash, revoked_at FROM app_tokens WHERE token_hash = ?`, wantHash).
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
	nowStr := s.now().UTC().Format(time.RFC3339Nano)
	_, err := s.write.ExecContext(ctx,
		`UPDATE app_tokens SET revoked_at = ? WHERE app_id = ? AND node_id = ?`,
		nowStr, appID, nodeID)
	return err
}

// WriteAppCredentialsFiles writes the per-app token (mode 0400) and hub CA
// certificate (mode 0444) into the app's read-only credentials directory
// (SEC-3, SEC-6).
func WriteAppCredentialsFiles(dir, token string, caCertPEM []byte) error {
	if dir == "" || token == "" || len(caCertPEM) == 0 {
		return errors.New("dir, token, and caCertPEM are required")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create credentials dir: %w", err)
	}
	if err := writeReadOnlyFile(filepath.Join(dir, "token"), []byte(token+"\n"), 0o400); err != nil {
		return err
	}
	if err := writeReadOnlyFile(filepath.Join(dir, "hub-ca.crt"), caCertPEM, 0o444); err != nil {
		return err
	}
	return nil
}

func writeReadOnlyFile(path string, data []byte, mode os.FileMode) error {
	_ = os.Remove(path)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := os.Chmod(tmp, mode); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("chmod %s: %w", filepath.Base(path), err)
	}
	return os.Rename(tmp, path)
}
