package dbmigrate

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// MoveRecordFile holds the note of a database switch made while the hub was
// stopped. The next hub start reads it once and writes the move into the audit
// log (#944). It holds no password.
const MoveRecordFile = "database-move-record.json"

// MoveRecord says what a switch changed, from where to where, and who ran it.
type MoveRecord struct {
	From   string    `json:"from"`
	To     string    `json:"to"`
	Action string    `json:"action"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at"`
}

// WriteMoveRecord leaves the note for the next hub start (0600, the data
// directory's owner only).
func WriteMoveRecord(dataDir string, r MoveRecord) error {
	if r.At.IsZero() {
		r.At = time.Now().UTC()
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dataDir, MoveRecordFile), b, 0o600, nil)
}

// ReadMoveRecord returns the note left for the next hub start, if there is one.
func ReadMoveRecord(dataDir string) (MoveRecord, bool) {
	var r MoveRecord
	b, err := os.ReadFile(filepath.Join(dataDir, MoveRecordFile))
	if err != nil {
		return MoveRecord{}, false
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return MoveRecord{}, false
	}
	return r, true
}

// RemoveMoveRecord removes the note once the hub has recorded it.
func RemoveMoveRecord(dataDir string) error {
	err := os.Remove(filepath.Join(dataDir, MoveRecordFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
