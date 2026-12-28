package automation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// MaxAutomations bounds the number of stored automations (ENG-6).
const MaxAutomations = 256

var (
	// ErrNotFound is returned when an automation id does not exist.
	ErrNotFound = errors.New("automation not found")
	// ErrExists is returned when creating an id that is already stored.
	ErrExists = errors.New("an automation with this id already exists")
	// ErrTooManyAutomations is returned when MaxAutomations would be exceeded.
	ErrTooManyAutomations = errors.New("maximum number of automations reached")
	// ErrChanged is returned when the automation was saved after the caller
	// read it.
	ErrChanged = errors.New("the automation changed; read it again")
)

// Record is one persisted automation row in the hub database (NODE-6). Owner
// is who saved it last.
type Record struct {
	Definition Definition `json:"definition"`
	Owner      string     `json:"owner"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// Store persists automation definitions in the shared hub database. Every
// write records its row for the standby in the same transaction.
type Store struct {
	write *sql.DB
	read  *sql.DB
	now   func() time.Time
	// mu serializes the writes: only the active hub writes (NODE-2), and the
	// count limit is a read followed by an insert, which PostgreSQL would not
	// serialize by itself.
	mu sync.Mutex
}

// NewStore creates an automation Store backed by write and read pools.
func NewStore(write, read *sql.DB) *Store {
	if read == nil {
		read = write
	}
	return &Store{write: write, read: read, now: time.Now}
}

const selectRecord = `SELECT owner, enabled, definition, created_at, updated_at FROM automations`

// scanRecord decodes one row. A stored definition was validated when it was
// saved, so it is read without the input limit of Parse: one large row must
// not make the whole list fail.
func scanRecord(scan func(...any) error) (Record, error) {
	var owner, defJSON, created, updated string
	var enabled int
	if err := scan(&owner, &enabled, &defJSON, &created, &updated); err != nil {
		return Record{}, err
	}
	var def Definition
	if err := json.Unmarshal([]byte(defJSON), &def); err != nil {
		return Record{}, fmt.Errorf("decode stored automation: %w", err)
	}
	def.normalize()
	def.Enabled = enabled != 0
	ct, _ := time.Parse(time.RFC3339Nano, created)
	ut, _ := time.Parse(time.RFC3339Nano, updated)
	return Record{Definition: def, Owner: owner, CreatedAt: ct, UpdatedAt: ut}, nil
}

// List returns all saved automation records ordered by id.
func (s *Store) List(ctx context.Context) ([]Record, error) {
	rows, err := s.read.QueryContext(ctx, selectRecord+` ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list automations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Record
	for rows.Next() {
		rec, err := scanRecord(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan automation: %w", err)
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// Get returns a single automation by id.
func (s *Store) Get(ctx context.Context, id string) (Record, error) {
	rec, err := scanRecord(s.read.QueryRowContext(ctx, selectRecord+` WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, fmt.Errorf("get automation: %w", err)
	}
	return rec, nil
}

// draft forces def to be a draft, validates it and encodes it.
func draft(def *Definition) (string, error) {
	def.Enabled = false
	def.normalize()
	if errs := Validate(*def); len(errs) > 0 {
		return "", errs[0]
	}
	raw, err := encode(*def)
	if err != nil {
		return "", fmt.Errorf("encode automation: %w", err)
	}
	return string(raw), nil
}

// inTx runs one write transaction, alone among the writes of this store.
func (s *Store) inTx(ctx context.Context, f func(*sql.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Create stores def as a new draft (Enabled=false). It returns ErrExists when
// the id is taken and ErrTooManyAutomations at the limit.
func (s *Store) Create(ctx context.Context, owner string, def Definition) (Record, error) {
	raw, err := draft(&def)
	if err != nil {
		return Record{}, err
	}
	now := s.now().UTC()
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		var count, same int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM automations WHERE id = ?`, def.ID).Scan(&same); err != nil {
			return err
		}
		if same > 0 {
			return ErrExists
		}
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM automations`).Scan(&count); err != nil {
			return err
		}
		if count >= MaxAutomations {
			return ErrTooManyAutomations
		}
		stamp := now.Format(time.RFC3339Nano)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO automations (id, name, owner, version, enabled, definition, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 0, ?, ?, ?)`,
			def.ID, def.Name, owner, def.Version, raw, stamp, stamp); err != nil {
			return err
		}
		return storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "automations", map[string]any{"id": def.ID})
	})
	if err != nil {
		return Record{}, fmt.Errorf("create automation: %w", err)
	}
	return Record{Definition: def, Owner: owner, CreatedAt: now, UpdatedAt: now}, nil
}

// Update replaces the stored automation def.ID with def, as a draft, and says
// which fields changed (their names, never their values: SEC-12). It returns
// ErrNotFound when there is none.
func (s *Store) Update(ctx context.Context, owner string, def Definition) (Record, []string, error) {
	raw, err := draft(&def)
	if err != nil {
		return Record{}, nil, err
	}
	now := s.now().UTC()
	var old Record
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		old, err = scanRecord(tx.QueryRowContext(ctx, selectRecord+` WHERE id = ?`, def.ID).Scan)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE automations SET name = ?, owner = ?, version = ?, enabled = 0, definition = ?, updated_at = ? WHERE id = ?`,
			def.Name, owner, def.Version, raw, now.Format(time.RFC3339Nano), def.ID); err != nil {
			return err
		}
		return storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "automations", map[string]any{"id": def.ID})
	})
	if err != nil {
		return Record{}, nil, fmt.Errorf("update automation: %w", err)
	}
	changed := ChangedFields(old.Definition, def)
	if old.Owner != owner {
		changed = append(changed, "owner")
	}
	return Record{Definition: def, Owner: owner, CreatedAt: old.CreatedAt, UpdatedAt: now}, changed, nil
}

// ChangedFields names the top-level fields that differ between two
// definitions, by their key in the model. The zero Definition as old names
// every field that is set.
func ChangedFields(old, def Definition) []string {
	var out []string
	add := func(name string, same bool) {
		if !same {
			out = append(out, name)
		}
	}
	add("version", old.Version == def.Version)
	add("name", old.Name == def.Name)
	add("enabled", old.Enabled == def.Enabled)
	add("node", old.Node == def.Node)
	add("trigger", old.Trigger == def.Trigger)
	add("condition", old.Condition == def.Condition)
	add("requires", len(old.Requires) == 0 && len(def.Requires) == 0 || reflect.DeepEqual(old.Requires, def.Requires))
	add("actions", len(old.Actions) == 0 && len(def.Actions) == 0 || reflect.DeepEqual(old.Actions, def.Actions))
	return out
}

// Delete removes an automation by id.
func (s *Store) Delete(ctx context.Context, id string) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM automations WHERE id = ?`, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		opts := storage.RecordOptions{Now: s.now()}
		// Its history and schedule slot go with it: a later automation of the
		// same id starts clean.
		if err := storage.RecordWhereDeletes(ctx, tx, opts, "automation_runs", []string{"id"}, `automation_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM automation_runs WHERE automation_id = ?`, id); err != nil {
			return err
		}
		if err := storage.RecordWhereDeletes(ctx, tx, opts, "automation_schedule_state", []string{"automation_id"}, `automation_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM automation_schedule_state WHERE automation_id = ?`, id); err != nil {
			return err
		}
		if err := storage.RecordWhereDeletes(ctx, tx, opts, "automation_keep_state", []string{"id"}, `automation_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM automation_keep_state WHERE automation_id = ?`, id); err != nil {
			return err
		}
		return storage.RecordRowDelete(ctx, tx, opts, "automations", map[string]any{"id": id})
	})
	if err != nil {
		return fmt.Errorf("delete automation: %w", err)
	}
	return nil
}
