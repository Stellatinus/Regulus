package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/dbmigrate"
	"github.com/CodexCircle/Regulus/internal/hub"
	"github.com/CodexCircle/Regulus/internal/storage"
)

// `regulus db migrate` and `regulus db switch` (#124, docs/database.md,
// "Moving to the other database"). The command runs the migration itself, so
// it needs the hub stopped: it takes the lock of the data directory, which a
// running hub holds, and that is what keeps the source from changing during
// the copy.

const dbMigrateUsage = `Usage: regulus db migrate --to postgres|sqlite [options]

Copies all the hub's data to the other kind of database, verifies it table by
table, and prepares the switch. The hub must be stopped (sudo systemctl stop
regulus). The source database is never changed or deleted; secret.key and the
certificate authority stay in the data directory and stay valid.

Target (PostgreSQL; defaults as for the database settings):
  --db-host HOST  --db-port 5432  --db-name regulus  --db-user regulus
  --db-sslmode prefer  --db-sslrootcert FILE  --db-schema NAME
  --password-file FILE   the password on the first line; without it the
                         password is asked at the terminal, without echo
Choices:
  --move-aside   a SQLite target that already has regulus.db: rename that
                 file (regulus.db.before-migration-TIME) instead of stopping
  --check        run the checks only, copy nothing
  --switch       after the verified copy, write the new settings into the
                 environment file at once (needs root); without it the switch
                 is prepared and made later with 'sudo regulus db switch'
  --json         print the checks and the result as JSON
  --config FILE  --env-file FILE (default /etc/regulus/regulus.env)

Exit status: 0 done, 1 a check or the copy failed, 2 usage error.
`

const dbSwitchUsage = `Usage: regulus db switch [--to sqlite|postgres] [--no-restart] [--env-file FILE] [--config FILE]

Without --to: makes the switch prepared by a migration. It checks that the
target still holds exactly the verified copy, writes the database settings
into the environment file (as the installer does), forgets the prepared
switch and restarts the hub. Run it as root.

--to sqlite|postgres: the way back, without copying. Points the settings at
the database of that kind the hub used before (it must hold the hub's data;
what was written to the current one since the move is not in it).

--no-restart   do not restart the service; the command to run is printed.
`

func dbMigrate(args []string, getenv func(string) string, stdin *os.File, stdout, stderr io.Writer, read passwordReader) int {
	envFile := defaultEnvFile
	var to, host, name, user, sslmode, rootcert, schema, passFile string
	var port int
	var moveAside, checkOnly, doSwitch, asJSON bool
	cfg, err := config.LoadWith("db migrate", withDefaultConfig(args, getenv), envWithFile(getenv, &envFile), stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&envFile, "env-file", defaultEnvFile, "file with the service's REGULUS_* variables")
		fs.StringVar(&to, "to", "", "postgres or sqlite")
		fs.StringVar(&host, "db-host", "", "PostgreSQL host")
		fs.IntVar(&port, "db-port", 5432, "PostgreSQL port")
		fs.StringVar(&name, "db-name", "regulus", "database name")
		fs.StringVar(&user, "db-user", "regulus", "role to connect as")
		fs.StringVar(&sslmode, "db-sslmode", "prefer", "sslmode")
		fs.StringVar(&rootcert, "db-sslrootcert", "", "CA file for verify-ca and verify-full")
		fs.StringVar(&schema, "db-schema", "", "schema (empty: public)")
		fs.StringVar(&passFile, "password-file", "", "file with the target's password on its first line")
		fs.BoolVar(&moveAside, "move-aside", false, "rename an existing SQLite target")
		fs.BoolVar(&checkOnly, "check", false, "run the checks only")
		fs.BoolVar(&doSwitch, "switch", false, "write the new settings after the verified copy")
		fs.BoolVar(&asJSON, "json", false, "print JSON")
		fs.Usage = func() { _, _ = fmt.Fprint(fs.Output(), dbMigrateUsage) }
	})
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus: %v\n", err)
		return 2
	}
	if to != storage.TypePostgres && to != storage.TypeSQLite {
		_, _ = fmt.Fprintln(stderr, "regulus db migrate: --to must be postgres or sqlite")
		return 2
	}
	source := cfg.Storage()
	target := dbmigrate.Target{Type: storage.TypeSQLite}
	if to == storage.TypePostgres {
		if host == "" {
			_, _ = fmt.Fprintln(stderr, "regulus db migrate: --db-host is required with --to postgres")
			return 2
		}
		target = dbmigrate.Target{Type: to, Host: host, Port: port, Name: name, User: user, SSLMode: sslmode, SSLRootCert: rootcert, Schema: schema}
		pw, err := targetPassword(passFile, stdin, stderr, read)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "regulus db migrate: %v\n", err)
			return 2
		}
		target.Password = pw
	}
	plan := dbmigrate.Plan{Source: source, Target: target.Config(cfg.DataDir), MoveAside: moveAside}

	// The hub must not run: its lock on the data directory is the proof.
	release, err := hub.LockDataDir(cfg.DataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus db migrate: %v\n(stop the hub first: sudo systemctl stop regulus; or move the data from the dashboard)\n", err)
		return 1
	}
	defer release()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := migrateOutput{Source: source.Describe(), Target: plan.Target.Describe()}
	if checkOnly {
		out.Checks = dbmigrate.Precheck(ctx, plan, dbmigrate.Env{})
		return printMigration(out, asJSON, stdout, stderr)
	}
	progress := func(p dbmigrate.Progress) {
		if !asJSON {
			_, _ = fmt.Fprintf(stderr, "\rcopying table %d of %d (%s), %d rows so far   ", p.Index, p.Tables, p.Table, p.Rows)
		}
	}
	res, err := dbmigrate.Run(ctx, plan, dbmigrate.Env{}, progress)
	if !asJSON {
		_, _ = fmt.Fprintln(stderr)
	}
	out.Checks, out.Result = res.Checks, &res
	if err != nil {
		out.Error = err.Error()
		return printMigration(out, asJSON, stdout, stderr)
	}
	pending := dbmigrate.Pending{Target: target, Source: res.Source, Schema: res.Report.Schema, Tables: res.Report.Tables, PreparedAt: time.Now().UTC(), PreparedBy: "regulus db migrate"}
	if err := dbmigrate.WritePending(cfg.DataDir, pending); err != nil {
		out.Error = "prepare the switch: " + err.Error()
		return printMigration(out, asJSON, stdout, stderr)
	}
	out.Next = "sudo regulus db switch --no-restart && sudo systemctl start regulus"
	if doSwitch {
		if _, err := dbmigrate.ApplyPending(ctx, cfg.DataDir, envFile); err != nil {
			out.Error = "switch: " + err.Error()
			return printMigration(out, asJSON, stdout, stderr)
		}
		out.Switched = true
		out.Next = "sudo systemctl start regulus"
	}
	return printMigration(out, asJSON, stdout, stderr)
}

// targetPassword reads the target's password from a file or the terminal. It
// is never a flag or an environment variable of this command.
func targetPassword(file string, stdin *os.File, stderr io.Writer, read passwordReader) (string, error) {
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		line, _, _ := strings.Cut(string(b), "\n")
		return strings.TrimSuffix(line, "\r"), nil
	}
	return read(stdin, "Password of the PostgreSQL user: ", stderr)
}

type migrateOutput struct {
	Source   string            `json:"source"`
	Target   string            `json:"target"`
	Checks   []dbmigrate.Check `json:"checks"`
	Result   *dbmigrate.Result `json:"result,omitempty"`
	Error    string            `json:"error,omitempty"`
	Switched bool              `json:"switched"`
	Next     string            `json:"next,omitempty"`
}

func printMigration(o migrateOutput, asJSON bool, stdout, stderr io.Writer) int {
	failed := o.Error != "" || dbmigrate.Failed(o.Checks) != nil
	if asJSON {
		if o.Result != nil {
			o.Result.Checks = nil // printed once, above
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(o)
	} else {
		_, _ = fmt.Fprintf(stdout, "From: %s\nTo:   %s\n\nChecks:\n", o.Source, o.Target)
		for _, c := range o.Checks {
			_, _ = fmt.Fprintf(stdout, "  %-7s %-13s %s\n", c.State, c.ID, c.Detail)
		}
		if o.Result != nil && o.Error == "" {
			r := o.Result.Report
			_, _ = fmt.Fprintf(stdout, "\nCopied and verified %d rows in %d tables (schema %d) in %s.\n", r.Rows(), len(r.Tables), r.Schema, o.Result.Finished.Sub(o.Result.Started).Round(time.Millisecond))
			for _, t := range r.Tables {
				_, _ = fmt.Fprintf(stdout, "  %-28s %8d rows  checksum %s\n", t.Name, t.Rows, t.Checksum)
			}
			if r.MovedAside != "" {
				_, _ = fmt.Fprintf(stdout, "The old file was moved to %s (not deleted).\n", r.MovedAside)
			}
			_, _ = fmt.Fprintln(stdout, "The source was not changed. secret.key and the certificate authority stay in the data directory and stay valid.")
			if o.Switched {
				_, _ = fmt.Fprintln(stdout, "The settings now point at the new database.")
			} else {
				_, _ = fmt.Fprintln(stdout, "The switch is prepared, not made.")
			}
			_, _ = fmt.Fprintf(stdout, "Next: %s\n", o.Next)
		}
	}
	if o.Error != "" {
		_, _ = fmt.Fprintf(stderr, "regulus db migrate: %s\n", o.Error)
	}
	if failed {
		return 1
	}
	return 0
}

func dbSwitch(args []string, getenv func(string) string, stdout, stderr io.Writer, restart func(context.Context) error) int {
	envFile := defaultEnvFile
	var to string
	var noRestart bool
	cfg, err := config.LoadWith("db switch", withDefaultConfig(args, getenv), envWithFile(getenv, &envFile), stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&envFile, "env-file", defaultEnvFile, "file with the service's REGULUS_* variables")
		fs.StringVar(&to, "to", "", "sqlite or postgres: go back without copying")
		fs.BoolVar(&noRestart, "no-restart", false, "do not restart the service")
		fs.Usage = func() { _, _ = fmt.Fprint(fs.Output(), dbSwitchUsage) }
	})
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus: %v\n", err)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	switch to {
	case "":
		p, err := dbmigrate.ApplyPending(ctx, cfg.DataDir, envFile)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "regulus db switch: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "The settings in %s now point at %s.\n", envFile, p.Target.Config(cfg.DataDir).Describe())
	case storage.TypeSQLite, storage.TypePostgres:
		t := dbmigrate.Target{Type: storage.TypeSQLite}
		if to == storage.TypePostgres {
			t = dbmigrate.TargetOf(cfg.Storage())
			t.Type = storage.TypePostgres
		}
		if _, err := dbmigrate.UseBackend(ctx, envFile, cfg.Storage().Describe(), t, cfg.DataDir); err != nil {
			_, _ = fmt.Fprintf(stderr, "regulus db switch: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "The settings in %s now point at %s.\n", envFile, t.Config(cfg.DataDir).Describe())
	default:
		_, _ = fmt.Fprintln(stderr, "regulus db switch: --to must be sqlite or postgres")
		return 2
	}
	if noRestart || restart == nil {
		_, _ = fmt.Fprintln(stdout, "Restart the hub to use it: sudo systemctl restart regulus")
		return 0
	}
	if err := restart(ctx); err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus db switch: the settings are written but the restart failed: %v\nRun: sudo systemctl restart regulus\n", err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, "The hub was restarted.")
	return 0
}
