package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"testing"

	"github.com/CodexCircle/Regulus/internal/dbmigrate"
	"github.com/CodexCircle/Regulus/internal/localstatus"
)

// TestSocketMoveSpeaksToTheHubsSocket checks the console's client against a
// fake hub on the local socket: paths, bodies, and the checks of a refused
// start.
func TestSocketMoveSpeaksToTheHubsSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "rgmv") // short: a socket path has a length limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ln, err := net.Listen("unix", localstatus.SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	mux := http.NewServeMux()
	answer := func(code int, v any) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			got = append(got, r.Method+" "+r.URL.Path)
			if r.Body != nil && r.ContentLength > 0 {
				var req dbmigrate.Request
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Target.Type == "" {
					t.Errorf("%s: body %+v, %v", r.URL.Path, req, err)
				}
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(v)
		}
	}
	p := localstatus.MigrationPath
	mux.Handle("GET "+p, answer(200, dbmigrate.Status{Phase: dbmigrate.PhaseIdle, CurrentType: "sqlite"}))
	mux.Handle("POST "+p+"/check", answer(200, map[string]any{"checks": []dbmigrate.Check{{ID: "target", State: "ok"}}}))
	mux.Handle("POST "+p, answer(409, map[string]any{"error": "some checks failed", "code": "migration_checks_failed",
		"checks": []dbmigrate.Check{{ID: "target_empty", State: "fail", Detail: "not empty"}}}))
	mux.Handle("POST "+p+"/cancel", answer(200, dbmigrate.Status{Phase: dbmigrate.PhaseIdle}))
	mux.Handle("POST "+p+"/switch", answer(200, dbmigrate.Status{Phase: dbmigrate.PhaseSwitchPrepared}))
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	c := socketMove{dataDir: func() (string, error) { return dir, nil }}
	ctx := context.Background()
	req := dbmigrate.Request{Target: dbmigrate.Target{Type: "postgres", Host: "db", Password: "pw"}}
	if st, err := c.Status(ctx); err != nil || st.CurrentType != "sqlite" {
		t.Fatalf("status %+v, %v", st, err)
	}
	if checks, err := c.Check(ctx, req); err != nil || len(checks) != 1 {
		t.Fatalf("check %+v, %v", checks, err)
	}
	st, err := c.Start(ctx, req)
	if err == nil || err.Error() != "some checks failed" || len(st.Checks) != 1 || st.Checks[0].Detail != "not empty" {
		t.Fatalf("start %+v, %v", st, err)
	}
	if st, err := c.Prepare(ctx); err != nil || st.Phase != dbmigrate.PhaseSwitchPrepared {
		t.Fatalf("prepare %+v, %v", st, err)
	}
	if st, err := c.Cancel(ctx); err != nil || st.Phase != dbmigrate.PhaseIdle {
		t.Fatalf("cancel %+v, %v", st, err)
	}
	if len(got) != 5 {
		t.Errorf("requests = %v", got)
	}
}
