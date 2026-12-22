package nodessh

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// Purpose is the purpose of the secret box that seals the private keys: the
// key is derived from the hub secret and this text, so what the two-factor
// secrets or the notification channels seal never opens here.
const Purpose = "regulus node ssh keys v1"

// States of the stored access.
const (
	StateOn  = "on"
	StateOff = "off"
)

// ErrNotFound is returned for a node with no stored access.
var ErrNotFound = errors.New("no SSH access is stored for this node")

const timeLayout = time.RFC3339Nano

// Info is the stored access of a node without any key material: what the API
// may show.
type Info struct {
	AgentID   string
	Username  string
	PublicKey string
	HostKey   string
	Port      int
	State     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Key is the stored access of a node with its private key, decrypted. It only
// comes out of Store.Get, for the one place that logs in. Printing it, with
// fmt or slog, shows no key.
type Key struct {
	Info
	// PrivateKey is the OpenSSH private key (PEM).
	PrivateKey []byte
}

// String never shows the private key.
func (k Key) String() string {
	return fmt.Sprintf("ssh access of %s (%s, %s)", k.AgentID, k.Username, k.State)
}

// GoString is String too, for %#v.
func (k Key) GoString() string { return k.String() }

// Format makes every verb print String, whatever fmt would do with the bytes.
func (k Key) Format(f fmt.State, _ rune) { _, _ = fmt.Fprint(f, k.String()) }

// LogValue keeps the private key out of structured logs.
func (k Key) LogValue() slog.Value {
	return slog.GroupValue(slog.String("agent", k.AgentID), slog.String("username", k.Username), slog.String("state", k.State))
}

// Store keeps the SSH access of the nodes in the hub database (table node_ssh).
type Store struct {
	db  *sql.DB
	rd  *sql.DB
	box *auth.SecretBox
	now func() time.Time
}

// NewStore makes the store. secret is the hub secret (auth.LoadOrCreateSecret).
func NewStore(db *sql.DB, secret []byte) (*Store, error) {
	box, err := auth.NewSecretBox(secret, Purpose)
	if err != nil {
		return nil, err
	}
	return &Store{db: db, rd: db, box: box, now: time.Now}, nil
}

// ReadFrom makes the store read from another pool (the read pool of the hub).
func (s *Store) ReadFrom(rd *sql.DB) *Store {
	s.rd = rd
	return s
}

func aadOf(agentID string) []byte { return []byte("node-ssh:" + agentID) }

// Save stores the access of a node, replacing the one it had (a node that
// enrolls again). The private key is encrypted here, tied to the agent id. The
// state is on.
func (s *Store) Save(ctx context.Context, agentID string, c Checked) error {
	if agentID == "" {
		return errors.New("an agent id is needed")
	}
	sealed, err := s.box.Seal(c.PrivateKey, aadOf(agentID))
	if err != nil {
		return err
	}
	nowTime := s.now()
	now := nowTime.UTC().Format(timeLayout)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO node_ssh (agent_id, username, public_key, private_key_enc, host_key, port, state, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, 'on', ?, ?)
		 ON CONFLICT (agent_id) DO UPDATE SET username = excluded.username, public_key = excluded.public_key,
		   private_key_enc = excluded.private_key_enc, host_key = excluded.host_key, port = excluded.port,
		   state = 'on', updated_at = excluded.updated_at`,
		agentID, c.Username, c.PublicKey, sealed, c.HostKey, c.Port, now, now); err != nil {
		return err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: nowTime}, "node_ssh", map[string]any{"agent_id": agentID}); err != nil {
		return err
	}
	return tx.Commit()
}

const infoColumns = `agent_id, username, public_key, host_key, port, state, created_at, updated_at`

type scanner interface{ Scan(...any) error }

func scanInfo(sc scanner, extra ...any) (Info, error) {
	var (
		i                Info
		created, updated string
		port             int64
	)
	dest := append([]any{&i.AgentID, &i.Username, &i.PublicKey, &i.HostKey, &port, &i.State, &created, &updated}, extra...)
	if err := sc.Scan(dest...); err != nil {
		return Info{}, err
	}
	i.Port = int(port)
	i.CreatedAt, _ = time.Parse(timeLayout, created)
	i.UpdatedAt, _ = time.Parse(timeLayout, updated)
	return i, nil
}

// Info returns the stored access of a node without its key, or ErrNotFound.
func (s *Store) Info(ctx context.Context, agentID string) (Info, error) {
	i, err := scanInfo(s.rd.QueryRowContext(ctx, `SELECT `+infoColumns+` FROM node_ssh WHERE agent_id = ?`, agentID))
	if errors.Is(err, sql.ErrNoRows) {
		return Info{}, ErrNotFound
	}
	return i, err
}

// Get returns the stored access of a node with its private key decrypted, or
// ErrNotFound. It reads from the write pool: a login right after an enrollment
// must see it.
func (s *Store) Get(ctx context.Context, agentID string) (Key, error) {
	var sealed string
	i, err := scanInfo(s.db.QueryRowContext(ctx, `SELECT `+infoColumns+`, private_key_enc FROM node_ssh WHERE agent_id = ?`, agentID), &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return Key{}, ErrNotFound
	}
	if err != nil {
		return Key{}, err
	}
	plain, err := s.box.Open(sealed, aadOf(agentID))
	if err != nil {
		return Key{}, errors.New("the stored SSH key cannot be opened (a different secret.key?)")
	}
	return Key{Info: i, PrivateKey: plain}, nil
}

// SetState changes the state of a stored access (on or off). It reports
// ErrNotFound for a node that has none.
func (s *Store) SetState(ctx context.Context, agentID, state string) error {
	if state != StateOn && state != StateOff {
		return fmt.Errorf("unknown state %q", state)
	}
	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE node_ssh SET state = ?, updated_at = ? WHERE agent_id = ?`,
		state, now.UTC().Format(timeLayout), agentID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "node_ssh", map[string]any{"agent_id": agentID}); err != nil {
		return err
	}
	return tx.Commit()
}

// Delete removes the stored access of a node, and reports whether there was
// one.
func (s *Store) Delete(ctx context.Context, agentID string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM node_ssh WHERE agent_id = ?`, agentID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		if err := storage.RecordRowDelete(ctx, tx, storage.RecordOptions{Now: s.now()}, "node_ssh", map[string]any{"agent_id": agentID}); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return n > 0, nil
}
