// forget.go lets an administrator forget a revoked server (#652): the record
// of the server goes, what only made sense with it goes, and the history of
// the disks that may have moved to another machine stays, detached from it.

package fleet

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// Audit events recorded when a server is forgotten (#652). Neither carries a
// name or any typed text (SEC-12): the target is the id of the server.
const (
	EventAgentForgotten    = "agent_forgotten"
	EventAgentForgetFailed = "agent_forget_refused"
)

// DetachedPrefix starts the id that stands for a forgotten server in the
// history that is kept (the identity history of the disks, #148).
const DetachedPrefix = "forgotten-"

// Errors of Forget.
var (
	// ErrNotRevoked: only a revoked server can be forgotten. A server that is
	// not revoked can still connect, so its record is not the hub's to drop.
	ErrNotRevoked = errors.New("only a revoked server can be forgotten: revoke it first")
	// ErrForgetName: the name typed to confirm is not the name of the server.
	ErrForgetName = errors.New("to forget a server, send its name as confirm_name")
)

// DetachedID is the id that replaces the id of a forgotten server in the
// disk identity history. It is derived from the id, so that every move out of
// the same forgotten server still reads as one server, and it carries no name.
// It cannot be turned back into the id (a SHA-256, truncated), and it is never
// the id of an enrolled server (an agent id starts with "agent-").
func DetachedID(id string) string {
	sum := sha256.Sum256([]byte("regulus forgotten server\x00" + id))
	return DetachedPrefix + hex.EncodeToString(sum[:6])
}

// IsDetachedID tells whether id stands for a forgotten server.
func IsDetachedID(id string) bool { return strings.HasPrefix(id, DetachedPrefix) }

// Detacher removes or detaches, inside the transaction of Forget, what the hub
// keeps about the server id outside the registry; detached is DetachedID(id).
// Nothing it does is visible unless the registry row goes too.
type Detacher func(ctx context.Context, tx *sql.Tx, id, detached string) error

// Forget removes the record of a revoked server from the registry, with
// detach doing the same for what the rest of the hub keeps, all in one
// transaction: either the server is forgotten or nothing changed (ENG-5).
// confirmName is what the administrator typed; it must be the name the server
// is shown with (its name, else its host name, else its id), compared without
// regard to case. The audit log is not touched, except for one new entry (the
// entries that name the server stay for their retention); a refusal is audited
// too (SEC-4). The same name can be enrolled again afterwards: names are not
// unique and the id of the new server is new.
func (s *Service) Forget(ctx context.Context, by, id, confirmName string, detach Detacher) error {
	refuse := func(why string, err error) error {
		s.record(ctx, by, EventAgentForgetFailed, id, why)
		return err
	}
	var (
		name, hostname string
		revoked        sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `SELECT name, hostname, revoked_at FROM agents WHERE id = ?`, id).Scan(&name, &hostname, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !revoked.Valid {
		return refuse("not revoked", ErrNotRevoked)
	}
	typed := strings.TrimSpace(confirmName)
	if typed == "" || !strings.EqualFold(typed, cmp.Or(name, hostname, id)) {
		return refuse("confirmation", ErrForgetName)
	}

	detached := DetachedID(id)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if detach != nil {
		if err := detach(ctx, tx, id, detached); err != nil {
			return err
		}
	}
	// revoked_at in the condition: a row that is somehow not revoked now is
	// not deleted.
	res, err := tx.ExecContext(ctx, `DELETE FROM agents WHERE id = ? AND revoked_at IS NOT NULL`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := storage.RecordRowDelete(ctx, tx, storage.RecordOptions{Now: s.now()}, "agents", map[string]any{"id": id}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.record(ctx, by, EventAgentForgotten, id, "disk history kept as "+detached)
	return nil
}
