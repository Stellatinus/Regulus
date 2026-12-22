package hub

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// Limits of a user's quick commands.
const (
	maxQuickCommands     = 50
	maxQuickSteps        = 20
	maxQuickNameChars    = 60
	maxQuickCommandChars = 1000
	maxQuickBytes        = 64 << 10
)

// quickSeedID is the id of the row that marks the default set as given (see
// migration 0024). It is never a command.
const quickSeedID = ""

// QuickStep is one command of a quick command.
type QuickStep struct {
	Command string `json:"command"`
}

// QuickCommand is a command or a chain of commands of the terminal. A single
// command is a chain of one step.
type QuickCommand struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Steps       []QuickStep `json:"steps"`
	StopOnError bool        `json:"stop_on_error"`
	// ReportResult adds the OSC 777 status report after each step. Off means
	// the step is typed as written: the dashboard cannot know when it ends or
	// whether it worked, so it shows no result. A stored command from before
	// this field, and a PUT that omits it, mean true (#722).
	ReportResult bool `json:"report_result"`
}

// QuickCommandStore keeps the quick commands of each user. *Hub implements it.
type QuickCommandStore interface {
	// QuickCommands returns the user's commands in order. A user who has never
	// had any gets the default set, which is saved so that it can be edited.
	QuickCommands(ctx context.Context, userID int64) ([]QuickCommand, error)
	// SetQuickCommands replaces the whole list. An item whose id is one of the
	// user's current ids keeps it; any other item gets a new id. It returns the
	// list as stored. The list must already be valid (ValidateQuickCommands).
	SetQuickCommands(ctx context.Context, userID int64, commands []QuickCommand) ([]QuickCommand, error)
}

// defaultQuickCommands is the set a user gets on the first read.
func defaultQuickCommands() []QuickCommand {
	one := func(name, command string) QuickCommand {
		return QuickCommand{Name: name, Steps: []QuickStep{{Command: command}}, StopOnError: true, ReportResult: true}
	}
	return []QuickCommand{
		one("uname -a", "uname -a"),
		one("uptime", "uptime"),
		one("df -h", "df -h"),
		one("free -h", "free -h"),
		one("systemctl --failed", "systemctl --failed"),
		one("ls -la", "ls -la"),
		one("clear", "clear"),
		{Name: "Update system", Steps: []QuickStep{{Command: "sudo apt update"}, {Command: "sudo apt upgrade -y"}}, StopOnError: true, ReportResult: true},
	}
}

// ValidateQuickCommands checks the limits of a list: at most 50 commands, each
// with a name of 1 to 60 characters and 1 to 20 steps of 1 to 1000 characters
// without a line break or a NUL. It returns the message for the user.
func ValidateQuickCommands(commands []QuickCommand) error {
	if len(commands) > maxQuickCommands {
		return fmt.Errorf("at most %d quick commands", maxQuickCommands)
	}
	seen := map[string]bool{}
	for i, c := range commands {
		n := i + 1
		if c.ID != "" {
			if seen[c.ID] {
				return fmt.Errorf("quick command %d: duplicate id", n)
			}
			seen[c.ID] = true
		}
		if l := utf8.RuneCountInString(c.Name); strings.TrimSpace(c.Name) == "" || l > maxQuickNameChars {
			return fmt.Errorf("quick command %d: the name must have 1 to %d characters", n, maxQuickNameChars)
		}
		if strings.ContainsAny(c.Name, "\x00\r\n") {
			return fmt.Errorf("quick command %d: the name cannot contain a line break or NUL", n)
		}
		if len(c.Steps) < 1 || len(c.Steps) > maxQuickSteps {
			return fmt.Errorf("quick command %d: it must have 1 to %d steps", n, maxQuickSteps)
		}
		for j, s := range c.Steps {
			if s.Command == "" || utf8.RuneCountInString(s.Command) > maxQuickCommandChars {
				return fmt.Errorf("quick command %d, step %d: the command must have 1 to %d characters", n, j+1, maxQuickCommandChars)
			}
			if strings.ContainsAny(s.Command, "\x00\r\n") {
				return fmt.Errorf("quick command %d, step %d: the command cannot contain a line break or NUL", n, j+1)
			}
		}
	}
	return nil
}

func newQuickID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// QuickCommands implements QuickCommandStore.
func (h *Hub) QuickCommands(ctx context.Context, userID int64) ([]QuickCommand, error) {
	list, seeded, err := readQuickCommands(ctx, h.store.Read, userID)
	if err != nil {
		return nil, err
	}
	if seeded {
		return list, nil
	}
	// First read: give the default set, unless another request did meanwhile.
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("seed quick commands: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if list, seeded, err = readQuickCommands(ctx, tx, userID); err != nil {
		return nil, err
	}
	if seeded {
		return list, nil
	}
	if list, err = replaceQuickCommands(ctx, tx, userID, defaultQuickCommands()); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("seed quick commands: %w", err)
	}
	return list, nil
}

// SetQuickCommands implements QuickCommandStore.
func (h *Hub) SetQuickCommands(ctx context.Context, userID int64, commands []QuickCommand) ([]QuickCommand, error) {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("save quick commands: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	current, _, err := readQuickCommands(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, c := range current {
		have[c.ID] = true
	}
	out := make([]QuickCommand, len(commands))
	for i, c := range commands {
		if !have[c.ID] {
			if c.ID, err = newQuickID(); err != nil {
				return nil, fmt.Errorf("save quick commands: %w", err)
			}
		}
		out[i] = c
	}
	if out, err = replaceQuickCommands(ctx, tx, userID, out); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("save quick commands: %w", err)
	}
	return out, nil
}

type quickQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// readQuickCommands returns the commands of a user in order and whether the
// default set was already given (the marker row exists).
func readQuickCommands(ctx context.Context, q quickQuerier, userID int64) (list []QuickCommand, seeded bool, err error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, name, steps_json, stop_on_error, report_result FROM terminal_quick_commands WHERE user_id = ? ORDER BY position, id`, userID)
	if err != nil {
		return nil, false, fmt.Errorf("read quick commands: %w", err)
	}
	defer func() { _ = rows.Close() }()
	list = []QuickCommand{}
	for rows.Next() {
		var c QuickCommand
		var steps string
		var stop, report int64
		if err := rows.Scan(&c.ID, &c.Name, &steps, &stop, &report); err != nil {
			return nil, false, fmt.Errorf("read quick commands: %w", err)
		}
		if c.ID == quickSeedID {
			seeded = true
			continue
		}
		if err := json.Unmarshal([]byte(steps), &c.Steps); err != nil {
			return nil, false, fmt.Errorf("read quick commands: steps of %s: %w", c.ID, err)
		}
		c.StopOnError = stop != 0
		c.ReportResult = report != 0
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("read quick commands: %w", err)
	}
	return list, seeded, nil
}

// replaceQuickCommands writes the list (ids must be set, or are made here for
// the empty ones) and the marker row, in the caller's transaction.
func replaceQuickCommands(ctx context.Context, tx *sql.Tx, userID int64, commands []QuickCommand) ([]QuickCommand, error) {
	if err := storage.RecordWhereDeletes(ctx, tx, storage.RecordOptions{}, "terminal_quick_commands", []string{"user_id", "id"}, `user_id = ?`, userID); err != nil {
		return nil, fmt.Errorf("save quick commands: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM terminal_quick_commands WHERE user_id = ?`, userID); err != nil {
		return nil, fmt.Errorf("save quick commands: %w", err)
	}
	nowTime := time.Now()
	now := nowTime.UTC().Format(time.RFC3339Nano)
	const insert = `INSERT INTO terminal_quick_commands (user_id, id, position, name, steps_json, stop_on_error, report_result, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`
	if _, err := tx.ExecContext(ctx, insert, userID, quickSeedID, -1, "", "[]", 1, 1, now); err != nil {
		return nil, fmt.Errorf("save quick commands: %w", err)
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: nowTime}, "terminal_quick_commands", map[string]any{"user_id": userID, "id": quickSeedID}); err != nil {
		return nil, fmt.Errorf("save quick commands: %w", err)
	}
	out := make([]QuickCommand, len(commands))
	for i, c := range commands {
		if c.ID == "" {
			id, err := newQuickID()
			if err != nil {
				return nil, fmt.Errorf("save quick commands: %w", err)
			}
			c.ID = id
		}
		steps, err := json.Marshal(c.Steps)
		if err != nil {
			return nil, fmt.Errorf("save quick commands: %w", err)
		}
		stop := 0
		if c.StopOnError {
			stop = 1
		}
		report := 0
		if c.ReportResult {
			report = 1
		}
		if _, err := tx.ExecContext(ctx, insert, userID, c.ID, i, c.Name, string(steps), stop, report, now); err != nil {
			return nil, fmt.Errorf("save quick commands: %w", err)
		}
		if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: nowTime}, "terminal_quick_commands", map[string]any{"user_id": userID, "id": c.ID}); err != nil {
			return nil, fmt.Errorf("save quick commands: %w", err)
		}
		out[i] = c
	}
	return out, nil
}

// quickCommandHandlers serves GET and PUT /api/me/quick-commands.
type quickCommandHandlers struct {
	store QuickCommandStore
	log   *slog.Logger
}

type quickCommandsJSON struct {
	Commands []QuickCommand `json:"commands"`
}

func (h quickCommandHandlers) get(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFrom(r.Context())
	if !ok || h.store == nil {
		writeJSONError(w, http.StatusNotFound, "quick commands are not available")
		return
	}
	list, err := h.store.QuickCommands(r.Context(), user.ID)
	if err != nil {
		h.log.Error("reading the quick commands failed", "err", err)
		writeInternal(w)
		return
	}
	writeJSONBody(w, http.StatusOK, quickCommandsJSON{Commands: list})
}

// put replaces the list of the logged-in user. The body is {"commands": [...]}
// up to 64 KiB; "stop_on_error" and "report_result" default to true (an older
// dashboard does not send them). It answers with the list as stored, with the
// ids of the new items.
func (h quickCommandHandlers) put(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFrom(r.Context())
	if !ok || h.store == nil {
		writeJSONError(w, http.StatusNotFound, "quick commands are not available")
		return
	}
	var body struct {
		Commands *[]struct {
			ID           string      `json:"id"`
			Name         string      `json:"name"`
			Steps        []QuickStep `json:"steps"`
			StopOnError  *bool       `json:"stop_on_error"`
			ReportResult *bool       `json:"report_result"`
		} `json:"commands"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxQuickBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "quick commands are too large (64 KiB at most)")
			return
		}
		writeJSONErrorCode(w, http.StatusBadRequest, "invalid JSON body", codeInvalidJSON)
		return
	}
	if body.Commands == nil {
		writeJSONError(w, http.StatusBadRequest, `"commands" is required`)
		return
	}
	commands := make([]QuickCommand, len(*body.Commands))
	for i, c := range *body.Commands {
		commands[i] = QuickCommand{ID: c.ID, Name: c.Name, Steps: c.Steps, StopOnError: c.StopOnError == nil || *c.StopOnError, ReportResult: c.ReportResult == nil || *c.ReportResult}
		if !commands[i].ReportResult {
			// Nobody reads the status, so there is nothing to stop on.
			commands[i].StopOnError = false
		}
	}
	if err := ValidateQuickCommands(commands); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	list, err := h.store.SetQuickCommands(r.Context(), user.ID, commands)
	if err != nil {
		h.log.Error("saving the quick commands failed", "err", err)
		writeInternal(w)
		return
	}
	writeJSONBody(w, http.StatusOK, quickCommandsJSON{Commands: list})
}
