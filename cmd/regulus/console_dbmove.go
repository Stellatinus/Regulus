// console_dbmove.go gives the console the move of the hub's database (#124):
// a client of the running hub's local socket (localstatus.MigrationPath) and,
// as root, the switch that `regulus db switch` makes (dbSwitchHook). See
// internal/console/dbmove.go and docs/database.md.

package main

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/dbmigrate"
	"github.com/CodexCircle/Regulus/internal/localstatus"
)

// socketMove is console.DBMoveClient over the hub's local socket. The data
// directory is read from the configuration at each call, as the hub reads it.
type socketMove struct {
	dataDir func() (string, error)
}

func (s socketMove) call(ctx context.Context, method, path string, body, out any) error {
	dir, err := s.dataDir()
	if err != nil {
		return err
	}
	return localstatus.Call(ctx, dir, method, localstatus.MigrationPath+path, body, out)
}

func (s socketMove) Status(ctx context.Context) (dbmigrate.Status, error) {
	var st dbmigrate.Status
	err := s.call(ctx, http.MethodGet, "", nil, &st)
	return st, err
}

func (s socketMove) Check(ctx context.Context, req dbmigrate.Request) ([]dbmigrate.Check, error) {
	var out struct {
		Checks []dbmigrate.Check `json:"checks"`
	}
	err := s.call(ctx, http.MethodPost, "/check", req, &out)
	return out.Checks, err
}

func (s socketMove) Start(ctx context.Context, req dbmigrate.Request) (dbmigrate.Status, error) {
	var st dbmigrate.Status // a refused start fills Checks
	err := s.call(ctx, http.MethodPost, "", req, &st)
	return st, err
}

func (s socketMove) Cancel(ctx context.Context) (dbmigrate.Status, error) {
	var st dbmigrate.Status
	err := s.call(ctx, http.MethodPost, "/cancel", nil, &st)
	return st, err
}

func (s socketMove) Prepare(ctx context.Context) (dbmigrate.Status, error) {
	var st dbmigrate.Status
	err := s.call(ctx, http.MethodPost, "/switch", nil, &st)
	return st, err
}

// dbMoveHooks returns the client and, for root only, the switch: it applies
// the prepared switch to /etc/regulus/regulus.env and restarts the hub,
// as `regulus db switch` does.
func dbMoveHooks(e env, file string) (socketMove, func(context.Context) (string, error)) {
	dataDir := func() (string, error) {
		cfg, _, err := config.Resolve(file, e.getenv)
		if err != nil {
			return "", err
		}
		return cfg.DataDir, nil
	}
	client := socketMove{dataDir: dataDir}
	if os.Geteuid() != 0 {
		return client, nil
	}
	return client, func(ctx context.Context) (string, error) {
		dir, err := dataDir()
		if err != nil {
			return "", err
		}
		p, err := dbmigrate.ApplyPending(ctx, dir, defaultEnvFile)
		if err != nil {
			return "", err
		}
		if err := restartService(ctx); err != nil {
			return "", fmt.Errorf("the settings in %s are written but the restart failed (%v): run sudo systemctl restart regulus", defaultEnvFile, err)
		}
		return fmt.Sprintf("%s: %s.", defaultEnvFile, p.Target.Config(dir).Describe()), nil
	}
}
