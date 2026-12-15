package dbmigrate

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// The switch. The hub runs as the unprivileged user regulus and cannot write
// the service's environment file (/etc/regulus/regulus.env, 0640
// root:regulus), which is where the installer keeps the database settings and
// the password; nor can it restart its own service. So a verified migration
// ends with a prepared switch: the target settings, password included, in
// PendingFile in the data directory (0600, the hub's user only, the directory
// that already holds secret.key). `regulus db switch`, run as root, checks
// that the target still holds exactly the verified copy, writes the settings
// into the environment file the way the installer does, removes the file and
// restarts the service. The console, which runs as root, does the same
// through that code. docs/decisions/data/database/0124-moving-between-sqlite-postgresql.md, "Moving between SQLite and
// PostgreSQL (#124)".

// PendingFile is the prepared switch inside the data directory.
const PendingFile = "database-switch.json"

// ErrNoPending: no switch has been prepared.
var ErrNoPending = errors.New("no database switch is prepared: move the data first (dashboard Settings, Database; the console; or regulus db migrate)")

// Pending is a prepared switch.
type Pending struct {
	Target     Target             `json:"target"`
	Source     string             `json:"source"`
	Schema     int                `json:"schema"`
	Tables     []storage.TableSum `json:"tables"`
	PreparedAt time.Time          `json:"prepared_at"`
	PreparedBy string             `json:"prepared_by"`
}

// WritePending stores p in the data directory, readable by its owner only.
func WritePending(dataDir string, p Pending) error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dataDir, PendingFile), b, 0o600, nil)
}

// ReadPending reads the prepared switch, or ErrNoPending.
func ReadPending(dataDir string) (Pending, error) {
	b, err := os.ReadFile(filepath.Join(dataDir, PendingFile))
	if errors.Is(err, os.ErrNotExist) {
		return Pending{}, ErrNoPending
	}
	if err != nil {
		return Pending{}, err
	}
	var p Pending
	if err := json.Unmarshal(b, &p); err != nil {
		return Pending{}, fmt.Errorf("%s is damaged: %w", PendingFile, err)
	}
	return p, nil
}

// RemovePending forgets a prepared switch (cancel, or after the switch).
func RemovePending(dataDir string) error {
	err := os.Remove(filepath.Join(dataDir, PendingFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// ApplyPending is the switch: it checks that the target still holds the
// verified copy, writes its settings into envFile and removes the prepared
// switch. It does not restart the service; the caller does.
func ApplyPending(ctx context.Context, dataDir, envFile string) (Pending, error) {
	p, err := ReadPending(dataDir)
	if err != nil {
		return p, err
	}
	cfg := p.Target.Config(dataDir)
	rep, err := storage.Check(ctx, cfg)
	if err != nil {
		return p, fmt.Errorf("the target: %w", err)
	}
	if rep.Schema != p.Schema {
		return p, fmt.Errorf("the target is at schema version %d, the copy was made at %d: move the data again", rep.Schema, p.Schema)
	}
	_, now, err := storage.Checksums(ctx, cfg)
	if err != nil {
		return p, fmt.Errorf("read the target: %w", err)
	}
	if err := sameTables(p.Tables, now); err != nil {
		return p, fmt.Errorf("the target no longer holds the verified copy (%v): move the data again", err)
	}
	if err := WriteEnv(envFile, p.Target, dataDir); err != nil {
		return p, err
	}
	// The next hub start records the move in its audit log (#944). A failure
	// to write this note must not stop a switch whose settings are written.
	_ = WriteMoveRecord(dataDir, MoveRecord{From: p.Source, To: cfg.Describe(), Action: "switch", By: p.PreparedBy, At: time.Now().UTC()})
	return p, RemovePending(dataDir)
}

// UseBackend is the way back: it points the settings at the database of the
// other kind that the hub used before (or at the one named), without copying
// anything. That database must already hold the hub's tables; whatever was
// written to the current one since the move is not in it.
func UseBackend(ctx context.Context, envFile, from string, t Target, dataDir string) (storage.Report, error) {
	cfg := t.Config(dataDir)
	rep, err := storage.Check(ctx, cfg)
	if err != nil {
		return rep, err
	}
	if rep.Schema == 0 {
		return rep, fmt.Errorf("%s holds no hub data: there is nothing to go back to", cfg.Describe())
	}
	var werr error
	if t.Type == storage.TypeSQLite {
		// Only the type changes: the PostgreSQL lines stay, unused, so the
		// way back to PostgreSQL is a switch again.
		werr = setEnv(envFile, dataDir, map[string]string{"REGULUS_DATABASE_TYPE": storage.TypeSQLite})
	} else {
		werr = WriteEnv(envFile, t, dataDir)
	}
	if werr == nil {
		_ = WriteMoveRecord(dataDir, MoveRecord{From: from, To: cfg.Describe(), Action: "switch", By: "regulus db switch", At: time.Now().UTC()})
	}
	return rep, werr
}

// WriteEnv writes the database settings of t into the environment file of the
// service, keeping every other line. For PostgreSQL every setting is written
// (empty ones removed, so the defaults apply); for SQLite only the type, so a
// later way back to PostgreSQL finds its settings. The password is written in
// double quotes with backslash and double quote escaped, as the installer
// does and systemd reads it. A new file is 0640 with the group of the data
// directory (regulus); an existing one keeps its mode and owner.
func WriteEnv(path string, t Target, dataDir string) error {
	if t.Type != storage.TypePostgres {
		return setEnv(path, dataDir, map[string]string{"REGULUS_DATABASE_TYPE": storage.TypeSQLite})
	}
	c := t.Config(dataDir)
	vals := map[string]string{
		"REGULUS_DATABASE_TYPE":        storage.TypePostgres,
		"REGULUS_DATABASE_HOST":        c.Host,
		"REGULUS_DATABASE_PORT":        strconv.Itoa(c.Port),
		"REGULUS_DATABASE_NAME":        c.Name,
		"REGULUS_DATABASE_USER":        c.User,
		"REGULUS_DATABASE_SSLMODE":     c.SSLMode,
		"REGULUS_DATABASE_SSLROOTCERT": c.SSLRootCert,
		"REGULUS_DATABASE_SCHEMA":      c.Schema,
		"REGULUS_DATABASE_PASSWORD":    "",
	}
	if c.Password != "" {
		vals["REGULUS_DATABASE_PASSWORD"] = QuoteEnv(c.Password)
	}
	return setEnv(path, dataDir, vals)
}

// QuoteEnv quotes a value for an environment file.
func QuoteEnv(v string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
}

// setEnv replaces the lines of the keys in vals (an empty value removes the
// line) and appends the ones that were not there.
func setEnv(path, dataDir string, vals map[string]string) error {
	var lines []string
	mode := os.FileMode(0o640)
	var like os.FileInfo
	if f, err := os.Open(path); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			lines = append(lines, sc.Text())
		}
		err = sc.Err()
		info, serr := f.Stat()
		_ = f.Close()
		if err != nil {
			return err
		}
		if serr == nil {
			mode, like = info.Mode().Perm(), info
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	} else if info, err := os.Stat(dataDir); err == nil {
		like = info // root:regulus, as the package leaves it, when the directory is regulus's
	}
	done := map[string]bool{}
	var out []string
	for _, line := range lines {
		k, _, ok := strings.Cut(strings.TrimSpace(line), "=")
		v, managed := vals[strings.TrimSpace(k)]
		if !ok || !managed || strings.HasPrefix(strings.TrimSpace(line), "#") {
			out = append(out, line)
			continue
		}
		key := strings.TrimSpace(k)
		if done[key] || v == "" {
			done[key] = true
			continue // a repeated line, or one to remove
		}
		out = append(out, key+"="+v)
		done[key] = true
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sortStrings(keys)
	for _, k := range keys {
		if !done[k] && vals[k] != "" {
			out = append(out, k+"="+vals[k])
		}
	}
	body := strings.Join(out, "\n")
	if body != "" {
		body += "\n"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeAtomic(path, []byte(body), mode, like)
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// writeAtomic writes path through a temporary file in the same directory, so
// a failure leaves the old file. When like is set the new file takes its
// group (the environment file stays root:regulus).
func writeAtomic(path string, b []byte, mode os.FileMode, like os.FileInfo) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		return err
	}
	if like != nil {
		chownGroup(f, like)
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
