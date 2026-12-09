package storage

import (
	"context"
	"errors"
	"strconv"
)

// The ids of the checks of an Inspection, in the order they are listed.
const (
	CheckEngine     = "engine"
	CheckReachable  = "reachable"
	CheckVersion    = "version"
	CheckPrivileges = "privileges"
	CheckMigrations = "migrations"
	CheckTLS        = "tls"
)

// The status of one check.
const (
	StatusOK      = "ok"
	StatusFailed  = "failed"
	StatusSkipped = "skipped" // not run, because an earlier check failed
	// StatusNotApplicable: the check means nothing for this engine (privileges
	// and TLS of a SQLite file).
	StatusNotApplicable = "not_applicable"
)

// CheckResult is one line of an Inspection. It is meant for a client that is
// not the person at the shell: it carries a Code that says what is wrong, and
// never the sentence of the database, which can quote an address, a user or
// the server's own words.
type CheckResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	// Value is what was found, when there is something to say: the engine, the
	// version, the TLS mode.
	Value string `json:"value,omitempty"`
	// Code is a Problem code, set when Status is failed.
	Code string `json:"code,omitempty"`
	// Args are numbers and words for the text of the check (the minimum
	// version, the schema levels, whether the connection is encrypted).
	Args map[string]string `json:"args,omitempty"`
}

// Inspection is the answer of Inspect: what `regulus db check` finds, as a list
// of checks.
type Inspection struct {
	// Engine is TypeSQLite or TypePostgres.
	Engine string `json:"engine"`
	// OK is true when no check failed.
	OK     bool          `json:"ok"`
	Checks []CheckResult `json:"checks"`
}

// Inspect runs Check, the same checks as `regulus db check`, and reports each
// step on its own: the engine, whether the database answered, whether its
// version is supported (PostgreSQL 14 or newer), whether the user has the
// privileges the hub needs, the level of the migrations and the TLS mode.
// Nothing that stays is changed. It never returns the password, the
// connection string, the address or the text of an error from the database.
func Inspect(ctx context.Context, cfg Config) Inspection {
	rep, err := Check(ctx, cfg)
	code := ""
	if err != nil {
		code = ProblemCode(err)
	}
	pg := cfg.IsPostgres()
	in := Inspection{Engine: backendType(cfg)}
	engine := "SQLite"
	if pg {
		engine = "PostgreSQL"
	}
	add := func(r CheckResult) { in.Checks = append(in.Checks, r) }
	add(CheckResult{ID: CheckEngine, Status: StatusOK, Value: engine})

	// The step the failure belongs to; every check after it is skipped.
	failedAt := ""
	if err != nil {
		switch {
		case !rep.Reached:
			failedAt = CheckReachable
		case code == ProblemVersionTooOld:
			failedAt = CheckVersion
		case pg && !rep.Privileged:
			failedAt = CheckPrivileges
		default:
			failedAt = CheckMigrations
		}
	}
	state := func(id string) string {
		if failedAt == id {
			return StatusFailed
		}
		return StatusOK
	}
	skip := func(id string) bool {
		order := []string{CheckReachable, CheckVersion, CheckPrivileges, CheckMigrations}
		fi, ci := -1, -1
		for i, o := range order {
			if o == failedAt {
				fi = i
			}
			if o == id {
				ci = i
			}
		}
		return fi >= 0 && ci > fi
	}
	result := func(id, value string, args map[string]string) CheckResult {
		if skip(id) {
			return CheckResult{ID: id, Status: StatusSkipped}
		}
		r := CheckResult{ID: id, Status: state(id), Value: value, Args: args}
		if r.Status == StatusFailed {
			r.Code = code
		}
		return r
	}

	// A SQLite file that does not exist yet is created at the first start: the
	// check answers, there is nothing more to read.
	fresh := !pg && err == nil && !rep.Created
	add(result(CheckReachable, "", nil))
	switch {
	case fresh:
		add(CheckResult{ID: CheckVersion, Status: StatusSkipped})
	default:
		v := ""
		if rep.Reached {
			v = rep.Version
		}
		var args map[string]string
		if pg {
			args = map[string]string{"min": strconv.Itoa(MinPostgresVersion)}
		}
		add(result(CheckVersion, v, args))
	}
	if pg {
		add(result(CheckPrivileges, "", nil))
	} else {
		add(CheckResult{ID: CheckPrivileges, Status: StatusNotApplicable})
	}
	switch {
	case fresh:
		add(CheckResult{ID: CheckMigrations, Status: StatusSkipped, Args: map[string]string{"known": strconv.Itoa(rep.Known)}})
	case skip(CheckMigrations):
		add(CheckResult{ID: CheckMigrations, Status: StatusSkipped})
	default:
		args := map[string]string{"known": strconv.Itoa(rep.Known)}
		var p *Problem
		if errors.As(err, &p) && p.Code == ProblemSchemaNewer {
			args["applied"] = strconv.Itoa(p.Applied)
		} else {
			args["applied"] = strconv.Itoa(rep.Schema)
		}
		r := result(CheckMigrations, strconv.Itoa(rep.Schema), args)
		add(r)
	}
	if pg {
		tls := CheckResult{ID: CheckTLS, Status: StatusOK, Value: cfg.SSLMode}
		if !rep.Reached {
			tls.Status = StatusSkipped
		} else if rep.Encrypted != nil {
			tls.Args = map[string]string{"encrypted": strconv.FormatBool(*rep.Encrypted)}
		}
		add(tls)
	} else {
		add(CheckResult{ID: CheckTLS, Status: StatusNotApplicable})
	}

	in.OK = true
	for _, c := range in.Checks {
		if c.Status == StatusFailed {
			in.OK = false
		}
	}
	return in
}
