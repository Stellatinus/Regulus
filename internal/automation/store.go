package automation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// MaxAutomations bounds the number of stored automations (ENG-6).
const MaxAutomations = 256

var (
	// ErrNotFound is returned when an automation id does not exist.
	ErrNotFound = errors.New("automation not found")
	// ErrTooManyAutomations is returned when MaxAutomations would be exceeded.
	ErrTooManyAutomations = errors.New("maximum number of automations reached")
)

// Record is one persisted automation row in the hub database (NODE-6).
type Record struct {
	Definition Definition `json:"definition"`
	Owner      string     `json:"owner"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// Store persists automation definitions in the shared hub database.
type Store struct {
	write *sql.DB
	read  *sql.DB
	now   func() time.Time
}

// NewStore creates an automation Store backed by write and read pools.
func NewStore(write, read *sql.DB) *Store {
	if read == nil {
		read = write
	}
	return &Store{write: write, read: read, now: time.Now}
}

// List returns all saved automation records ordered by id.
func (s *Store) List(ctx context.Context) ([]Record, error) {
	rows, err := s.read.QueryContext(ctx,
		`SELECT owner, enabled, definition, created_at, updated_at FROM automations ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list automations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Record
	for rows.Next() {
		var owner, defJSON, createdStr, updatedStr string
		var enabled int
		if err := rows.Scan(&owner, &enabled, &defJSON, &createdStr, &updatedStr); err != nil {
			return nil, fmt.Errorf("scan automation: %w", err)
		}
		def, err := Parse([]byte(defJSON))
		if err != nil {
			return nil, fmt.Errorf("decode stored automation: %w", err)
		}
		def.Enabled = enabled != 0
		ct, _ := time.Parse(time.RFC3339Nano, createdStr)
		ut, _ := time.Parse(time.RFC3339Nano, updatedStr)
		out = append(out, Record{Definition: def, Owner: owner, CreatedAt: ct, UpdatedAt: ut})
	}
	return out, rows.Err()
}

// Get returns a single automation by id.
func (s *Store) Get(ctx context.Context, id string) (Record, error) {
	var owner, defJSON, createdStr, updatedStr string
	var enabled int
	err := s.read.QueryRowContext(ctx,
		`SELECT owner, enabled, definition, created_at, updated_at FROM automations WHERE id = ?`, id).
		Scan(&owner, &enabled, &defJSON, &createdStr, &updatedStr)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, fmt.Errorf("get automation: %w", err)
	}
	def, err := Parse([]byte(defJSON))
	if err != nil {
		return Record{}, fmt.Errorf("decode stored automation: %w", err)
	}
	def.Enabled = enabled != 0
	ct, _ := time.Parse(time.RFC3339Nano, createdStr)
	ut, _ := time.Parse(time.RFC3339Nano, updatedStr)
	return Record{Definition: def, Owner: owner, CreatedAt: ct, UpdatedAt: ut}, nil
}

// SaveDraft validates def, forces Enabled=false (draft), and inserts or updates
// it in the database.
func (s *Store) SaveDraft(ctx context.Context, owner string, def Definition) (Record, error) {
	def.Enabled = false
	if errs := Validate(def); len(errs) > 0 {
		return Record{}, errs[0]
	}
	raw, err := json.Marshal(def)
	if err != nil {
		return Record{}, fmt.Errorf("encode automation: %w", err)
	}
	now := s.now().UTC()
	nowStr := now.Format(time.RFC3339Nano)

	var existingCreated string
	err = s.read.QueryRowContext(ctx, `SELECT created_at FROM automations WHERE id = ?`, def.ID).Scan(&existingCreated)
	if errors.Is(err, sql.ErrNoRows) {
		var count int
		if err := s.read.QueryRowContext(ctx, `SELECT COUNT(*) FROM automations`).Scan(&count); err != nil {
			return Record{}, fmt.Errorf("count automations: %w", err)
		}
		if count >= MaxAutomations {
			return Record{}, ErrTooManyAutomations
		}
		if _, err := s.write.ExecContext(ctx,
			`INSERT INTO automations (id, name, owner, version, enabled, definition, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 0, ?, ?, ?)`,
			def.ID, def.Name, owner, def.Version, string(raw), nowStr, nowStr); err != nil {
			return Record{}, fmt.Errorf("insert automation: %w", err)
		}
		return Record{Definition: def, Owner: owner, CreatedAt: now, UpdatedAt: now}, nil
	}
	if err != nil {
		return Record{}, fmt.Errorf("check automation: %w", err)
	}
	if _, err := s.write.ExecContext(ctx,
		`UPDATE automations SET name = ?, owner = ?, version = ?, enabled = 0, definition = ?, updated_at = ? WHERE id = ?`,
		def.Name, owner, def.Version, string(raw), nowStr, def.ID); err != nil {
		return Record{}, fmt.Errorf("update automation: %w", err)
	}
	ct, _ := time.Parse(time.RFC3339Nano, existingCreated)
	return Record{Definition: def, Owner: owner, CreatedAt: ct, UpdatedAt: now}, nil
}

// Delete removes an automation by id.
func (s *Store) Delete(ctx context.Context, id string) error {
	res, err := s.write.ExecContext(ctx, `DELETE FROM automations WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete automation: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete automation rows: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
