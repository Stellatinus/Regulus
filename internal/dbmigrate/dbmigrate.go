// Package dbmigrate moves the hub's data from SQLite to PostgreSQL or back
// (#124, docs/database.md "Moving to the other database"). It holds the one
// implementation behind the three ways in (`regulus db migrate`, the console
// and the dashboard): the checks made before anything starts, the run (the
// copy itself is storage.Copy, verified table by table), the check of the
// source afterwards, and the hand-off of the switch: the prepared settings
// (Pending) that `regulus db switch`, run as root, writes into the service's
// environment file before the hub is restarted.
//
// It never changes or deletes the source database, never touches secret.key
// or the certificate authority in the data directory, never restarts the
// service and never asks for root itself. It does not put the hub into
// maintenance either: the hub does that around Run (internal/hub), and the
// command refuses to run while a hub holds the data directory.
package dbmigrate

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// Target is the database to move to, as the person gives it. Password is
// held in memory only until the switch is prepared.
type Target struct {
	Type        string `json:"type"`
	Host        string `json:"host,omitempty"`
	Port        int    `json:"port,omitempty"`
	Name        string `json:"name,omitempty"`
	User        string `json:"user,omitempty"`
	Password    string `json:"password,omitempty"`
	SSLMode     string `json:"sslmode,omitempty"`
	SSLRootCert string `json:"sslrootcert,omitempty"`
	Schema      string `json:"schema,omitempty"`
}

// Config is the storage configuration of the target, with the defaults of
// the settings (port 5432, database and user regulus, sslmode prefer). A
// SQLite target is always the data directory of the hub.
func (t Target) Config(dataDir string) storage.Config {
	if t.Type != storage.TypePostgres {
		return storage.Config{Type: storage.TypeSQLite, DataDir: dataDir}
	}
	c := storage.Config{
		Type: storage.TypePostgres, DataDir: dataDir, Host: t.Host, Port: t.Port, Name: t.Name, User: t.User,
		Password: t.Password, SSLMode: t.SSLMode, SSLRootCert: t.SSLRootCert, Schema: t.Schema,
	}
	if c.Port == 0 {
		c.Port = 5432
	}
	if c.Name == "" {
		c.Name = "regulus"
	}
	if c.User == "" {
		c.User = "regulus"
	}
	if c.SSLMode == "" {
		c.SSLMode = storage.DefaultSSLMode(c.Host)
	}
	return c
}

// TargetOf is the Target of a storage configuration.
func TargetOf(c storage.Config) Target {
	if !c.IsPostgres() {
		return Target{Type: storage.TypeSQLite}
	}
	return Target{
		Type: storage.TypePostgres, Host: c.Host, Port: c.Port, Name: c.Name, User: c.User, Password: c.Password,
		SSLMode: c.SSLMode, SSLRootCert: c.SSLRootCert, Schema: c.Schema,
	}
}

// Plan is one migration: from the hub's database to another.
type Plan struct {
	Source storage.Config
	Target storage.Config
	// MoveAside lets a SQLite target that has a database file go ahead: the
	// file is renamed, never deleted (storage.CopyOptions.MoveAside).
	MoveAside bool
}

// Env is what the checks need from where they run.
type Env struct {
	// Busy returns why the hub is busy with something a migration must not
	// overlap (an update, a rollout), or "".
	Busy func(context.Context) string
	// Redundancy returns why a migration would break a redundant hub or a
	// hub change in progress, or "". Nil means none can exist (see
	// docs/hub-redundancy.md: the code has no redundant hub yet).
	Redundancy func(context.Context) string
	// FreeSpace returns the bytes free for an unprivileged user on the file
	// system of dir. Nil uses the operating system.
	FreeSpace func(dir string) (int64, error)
}

// The checks, in the order they are shown.
const (
	CheckBackends     = "backends"
	CheckSourceSchema = "source_schema"
	CheckTarget       = "target"
	CheckTargetEmpty  = "target_empty"
	CheckDiskSpace    = "disk_space"
	CheckBusy         = "busy"
	CheckRedundancy   = "redundancy"
)

// States of a check. Only StateFail stops a migration.
const (
	StateOK      = "ok"
	StateWarn    = "warn"
	StateFail    = "fail"
	StateSkipped = "skipped"
)

// Check is the result of one check. Detail is an English sentence for the
// person (the database's own message when it refused); the interfaces show a
// translated title for ID.
type Check struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}

// ErrChecksFailed is returned by Run when a check failed; the checks say which.
var ErrChecksFailed = errors.New("a check failed: nothing was copied")

// ErrSourceChanged is returned when the source no longer matches the copy
// after it was made: something wrote to it during the copy. The switch must
// not be made from that copy.
var ErrSourceChanged = errors.New("the source changed during the copy")

// Failed returns the first failed check, or nil.
func Failed(checks []Check) *Check {
	for i := range checks {
		if checks[i].State == StateFail {
			return &checks[i]
		}
	}
	return nil
}

// Precheck runs every check and returns them all, failed ones included, so
// the person sees everything at once. It changes nothing.
func Precheck(ctx context.Context, p Plan, env Env) []Check {
	var out []Check
	add := func(id, state, detail string) { out = append(out, Check{ID: id, State: state, Detail: detail}) }

	if err := p.Target.Validate(); err != nil {
		add(CheckBackends, StateFail, "the target settings are not valid: "+err.Error())
		return out
	}
	if p.Source.IsPostgres() == p.Target.IsPostgres() {
		add(CheckBackends, StateFail, "the hub already uses "+backendName(p.Source)+": choose the other database")
		return out
	}
	add(CheckBackends, StateOK, "from "+p.Source.Describe()+" to "+p.Target.Describe())

	// The source: reachable, and at the schema of this release.
	src, err := storage.Check(ctx, p.Source)
	switch {
	case err != nil:
		add(CheckSourceSchema, StateFail, "the hub's database: "+err.Error())
	case src.Schema != src.Known:
		add(CheckSourceSchema, StateFail, fmt.Sprintf("the hub's database is at schema version %d and this Regulus at %d: restart the hub so it applies its migrations, then try again", src.Schema, src.Known))
	default:
		add(CheckSourceSchema, StateOK, fmt.Sprintf("schema version %d, the newest this Regulus knows", src.Schema))
	}

	// The target: reachable, a supported version, the privileges.
	tgt, err := storage.Check(ctx, p.Target)
	targetOK := err == nil
	switch {
	case err != nil:
		add(CheckTarget, StateFail, err.Error())
	case p.Target.IsPostgres():
		add(CheckTarget, StateOK, "PostgreSQL "+tgt.Version+": reachable, and the user can create the tables and the extension")
	default:
		add(CheckTarget, StateOK, "a new file "+storage.SQLitePath(p.Target.DataDir))
	}

	if targetOK {
		st, err := storage.InspectTarget(ctx, p.Target)
		switch {
		case err != nil:
			add(CheckTargetEmpty, StateFail, err.Error())
		case st.Empty:
			add(CheckTargetEmpty, StateOK, "the target has no hub data")
		case !p.Target.IsPostgres() && p.MoveAside:
			add(CheckTargetEmpty, StateWarn, "the data directory already has "+storage.SQLitePath(p.Target.DataDir)+": it will be renamed to "+storage.FileName+".before-migration-TIME, not deleted")
		case !p.Target.IsPostgres():
			add(CheckTargetEmpty, StateFail, "the data directory already has "+storage.SQLitePath(p.Target.DataDir)+" (schema version "+strconv.Itoa(st.Schema)+"): choose to move it aside, or move it yourself")
		default:
			add(CheckTargetEmpty, StateFail, fmt.Sprintf("the target already has the hub's tables (schema version %d): use an empty database or another schema; nothing in it is ever deleted by Regulus", st.Schema))
		}
	} else {
		add(CheckTargetEmpty, StateSkipped, "the target could not be checked")
	}

	out = append(out, diskCheck(ctx, p, env))

	if env.Busy != nil {
		if why := env.Busy(ctx); why != "" {
			add(CheckBusy, StateFail, why+": wait until it has finished")
		} else {
			add(CheckBusy, StateOK, "no update or rollout is running")
		}
	} else {
		add(CheckBusy, StateOK, "no update or rollout is running")
	}
	if env.Redundancy != nil {
		if why := env.Redundancy(ctx); why != "" {
			add(CheckRedundancy, StateFail, why)
		} else {
			add(CheckRedundancy, StateOK, "no other hub uses this database")
		}
	} else {
		add(CheckRedundancy, StateOK, "no redundant hub: this version of Regulus has none")
	}
	return out
}

func backendName(c storage.Config) string {
	if c.IsPostgres() {
		return "PostgreSQL"
	}
	return "SQLite"
}

// diskCheck compares the size of the data with the free space where the copy
// goes. A SQLite source is first copied into its data directory (the
// snapshot of storage.Export); a SQLite target is built next to its final
// name. The space of a PostgreSQL server cannot be seen from here.
func diskCheck(ctx context.Context, p Plan, env Env) Check {
	size, err := storage.Size(ctx, p.Source)
	if err != nil {
		return Check{ID: CheckDiskSpace, State: StateWarn, Detail: "the size of the data could not be read: " + err.Error()}
	}
	free := env.FreeSpace
	if free == nil {
		free = freeSpace
	}
	// The hub's data directory receives the snapshot of a SQLite source, or
	// the new file of a SQLite target; twice the size leaves room for the
	// difference in how the two store the same rows.
	need := size * 2
	have, err := free(p.Source.DataDir)
	if err != nil {
		return Check{ID: CheckDiskSpace, State: StateWarn, Detail: "the free space could not be read: " + err.Error()}
	}
	if have < need {
		return Check{ID: CheckDiskSpace, State: StateFail, Detail: fmt.Sprintf("the data takes about %s and %s is free in %s; free at least %s", HumanSize(size), HumanSize(have), p.Source.DataDir, HumanSize(need))}
	}
	detail := fmt.Sprintf("the data takes about %s; %s is free in %s", HumanSize(size), HumanSize(have), p.Source.DataDir)
	if p.Target.IsPostgres() {
		detail += "; the space on the PostgreSQL server is not visible from here"
	}
	return Check{ID: CheckDiskSpace, State: StateOK, Detail: detail}
}

// Progress is what a running migration reports.
type Progress = storage.CopyProgress

// Result is a finished, verified migration.
type Result struct {
	Source   string             `json:"source"`
	Target   string             `json:"target"`
	Report   storage.CopyReport `json:"report"`
	Started  time.Time          `json:"started"`
	Finished time.Time          `json:"finished"`
	Checks   []Check            `json:"checks"`
}

// Run checks the plan, copies the data, and reads the source again to make
// sure nothing wrote to it meanwhile. It returns ErrChecksFailed (with the
// checks), a copy error (the target as it was), or ErrSourceChanged (the
// target holds a copy that must not be used).
func Run(ctx context.Context, p Plan, env Env, progress func(Progress)) (Result, error) {
	res := Result{Source: p.Source.Describe(), Target: p.Target.Describe(), Started: time.Now()}
	res.Checks = Precheck(ctx, p, env)
	if c := Failed(res.Checks); c != nil {
		return res, fmt.Errorf("%w: %s", ErrChecksFailed, c.Detail)
	}
	rep, err := storage.Copy(ctx, p.Source, p.Target, storage.CopyOptions{MoveAside: p.MoveAside, Progress: progress})
	if err != nil {
		return res, err
	}
	res.Report = rep
	_, again, err := storage.Checksums(ctx, p.Source)
	if err != nil {
		return res, fmt.Errorf("read the source again: %w", err)
	}
	if err := sameTables(rep.Tables, again); err != nil {
		return res, fmt.Errorf("%w: %v", ErrSourceChanged, err)
	}
	res.Finished = time.Now()
	return res, nil
}

// sameTables compares two lists of table sums by name.
func sameTables(want, got []storage.TableSum) error {
	if len(want) != len(got) {
		return fmt.Errorf("%d tables against %d", len(want), len(got))
	}
	by := map[string]storage.TableSum{}
	for _, s := range got {
		by[s.Name] = s
	}
	for _, w := range want {
		g, ok := by[w.Name]
		if !ok {
			return fmt.Errorf("table %s is missing", w.Name)
		}
		if err := storage.SameSum(w, g); err != nil {
			return err
		}
	}
	return nil
}

// HumanSize writes a number of bytes for people.
func HumanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return strconv.FormatInt(n, 10) + " B"
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGT"[exp])
}
