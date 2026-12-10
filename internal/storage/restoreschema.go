package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// The PostgreSQL side of the restore from the dashboard (#651,
// docs/backup.md "Restore from the dashboard: design"). A backup is imported
// into a staging schema of its own, never into the live one; the swap then
// moves the live tables into a schema that keeps them and the staged tables
// into the live schema, in one transaction. ALTER TABLE ... SET SCHEMA moves a
// table with its indexes, constraints and identity sequences, and needs only
// the ownership of the table (the hub made it) and CREATE on the schemas,
// which the hub's user has on the schema it created.

// ErrSwapBusy: another hub holds the active-hub lock of the live schema, so the
// swap would change the tables under a running hub.
var ErrSwapBusy = errors.New("another hub is running on this database")

// PostgresSchema is the schema the hub's tables are in: database.schema, or
// the server's current schema (normally public) when that is empty.
func PostgresSchema(ctx context.Context, cfg Config) (string, error) {
	if !cfg.IsPostgres() {
		return "", errors.New("not a PostgreSQL configuration")
	}
	if cfg.Schema != "" {
		return cfg.Schema, nil
	}
	db, err := openPool(cfg)
	if err != nil {
		return "", err
	}
	defer func() { _ = db.Close() }()
	if err := waitFor(ctx, db, cfg); err != nil {
		return "", err
	}
	return verifySchema(ctx, db, cfg)
}

// ResetSchema drops the schema name with what it holds, if it exists, and
// creates it empty. It is for the staging schema of a restore only.
func ResetSchema(ctx context.Context, cfg Config, name string) error {
	return onPostgres(ctx, cfg, func(db *sql.DB) error {
		if !identifierRE(name) {
			return fmt.Errorf("invalid schema name %q", name)
		}
		if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS `+quoteIdent(name)+` CASCADE`); err != nil {
			return fmt.Errorf("drop the schema %s: %s", name, Explain(err))
		}
		if _, err := db.ExecContext(ctx, `CREATE SCHEMA `+quoteIdent(name)); err != nil {
			return fmt.Errorf("create the schema %s (the database user needs CREATE on the database): %s", name, Explain(err))
		}
		return nil
	})
}

// DropSchema drops the schema name with what it holds, if it exists.
func DropSchema(ctx context.Context, cfg Config, name string) error {
	return onPostgres(ctx, cfg, func(db *sql.DB) error {
		if !identifierRE(name) {
			return fmt.Errorf("invalid schema name %q", name)
		}
		_, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS `+quoteIdent(name)+` CASCADE`)
		return err
	})
}

// SchemaExists reports whether the schema name exists.
func SchemaExists(ctx context.Context, cfg Config, name string) (bool, error) {
	var n int
	err := onPostgres(ctx, cfg, func(db *sql.DB) error {
		return db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_namespace WHERE nspname = ?`, name).Scan(&n)
	})
	return n > 0, err
}

// SwapSchemaTables moves, in one transaction, every table of the schema live
// into a new schema old, then every table of staging into live, and drops
// staging. Either all of it happens or none. It refuses (ErrSwapBusy) when
// another hub holds the active-hub lock of live.
func SwapSchemaTables(ctx context.Context, cfg Config, live, staging, old string) error {
	for _, n := range []string{live, staging, old} {
		if !identifierRE(n) {
			return fmt.Errorf("invalid schema name %q", n)
		}
	}
	return onPostgres(ctx, cfg, func(db *sql.DB) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback() //nolint:errcheck // no-op after a successful commit
		var got bool
		if err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtext('regulus-active-hub:' || ?))`, live).Scan(&got); err != nil {
			return err
		}
		if !got {
			return ErrSwapBusy
		}
		tables := func(schema string) ([]string, error) {
			return queryStrings(ctx, tx, `SELECT tablename FROM pg_tables WHERE schemaname = ? ORDER BY tablename`, schema)
		}
		liveTables, err := tables(live)
		if err != nil {
			return err
		}
		stagedTables, err := tables(staging)
		if err != nil {
			return err
		}
		if len(stagedTables) == 0 {
			return errors.New("the staging schema has no tables")
		}
		if _, err := tx.ExecContext(ctx, `CREATE SCHEMA `+quoteIdent(old)); err != nil {
			return fmt.Errorf("create the schema %s: %s", old, Explain(err))
		}
		for _, t := range liveTables {
			if _, err := tx.ExecContext(ctx, `ALTER TABLE `+quoteIdent(live)+`.`+quoteIdent(t)+` SET SCHEMA `+quoteIdent(old)); err != nil {
				return fmt.Errorf("move %s.%s: %s", live, t, Explain(err))
			}
		}
		for _, t := range stagedTables {
			if _, err := tx.ExecContext(ctx, `ALTER TABLE `+quoteIdent(staging)+`.`+quoteIdent(t)+` SET SCHEMA `+quoteIdent(live)); err != nil {
				return fmt.Errorf("move %s.%s: %s", staging, t, Explain(err))
			}
		}
		if _, err := tx.ExecContext(ctx, `DROP SCHEMA `+quoteIdent(staging)); err != nil {
			return fmt.Errorf("drop the schema %s: %s", staging, Explain(err))
		}
		return tx.Commit()
	})
}

func onPostgres(ctx context.Context, cfg Config, do func(*sql.DB) error) error {
	if !cfg.IsPostgres() {
		return errors.New("not a PostgreSQL configuration")
	}
	db, err := openPool(cfg)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if err := waitFor(ctx, db, cfg); err != nil {
		return err
	}
	return do(db)
}
