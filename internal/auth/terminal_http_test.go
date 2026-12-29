package auth

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestTerminalOverHTTP(t *testing.T) {
	t.Parallel()
	s := newService(t)
	ctx := context.Background()
	admin, _ := setup(t, s)

	if s.TerminalOverHTTP() {
		t.Fatal("the terminal over plain HTTP must be off by default")
	}
	if err := s.SetTerminalOverHTTP(ctx, admin, true); err != nil {
		t.Fatal(err)
	}
	if !s.TerminalOverHTTP() {
		t.Fatal("not on after turning it on")
	}
	// It survives a restart.
	s2, err := New(ctx, s.store.db, quietLog(), WithSecret(testSecret))
	if err != nil || !s2.TerminalOverHTTP() {
		t.Fatalf("after restart: %v, %v", s2.TerminalOverHTTP(), err)
	}
	if err := s.SetTerminalOverHTTP(ctx, admin, false); err != nil {
		t.Fatal(err)
	}
	if s.TerminalOverHTTP() {
		t.Fatal("still on after turning it off")
	}
}

func TestHTTPTerminalOverHTTP(t *testing.T) {
	t.Parallel()
	s := newService(t)
	admin, _ := setup(t, s)
	addUser(t, s, admin, "eve", RoleViewer)
	c := newClient(t, s)
	loginAs(t, c, "admin", goodPassword)

	if rec := c.do("GET", "/api/settings/terminal-http", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"terminal_over_http":false`) {
		t.Fatalf("default: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do("PUT", "/api/settings/terminal-http", map[string]any{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing value: %d %s", rec.Code, rec.Body)
	}
	if rec := c.do("PUT", "/api/settings/terminal-http", map[string]bool{"terminal_over_http": true}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"terminal_over_http":true`) {
		t.Fatalf("turn on: %d %s", rec.Code, rec.Body)
	}
	if !s.TerminalOverHTTP() {
		t.Fatal("the service does not know it is on")
	}

	// A viewer neither sees nor changes it.
	viewer := newClient(t, s)
	loginAs(t, viewer, "eve", otherPassword)
	for _, method := range []string{"GET", "PUT"} {
		if rec := viewer.do(method, "/api/settings/terminal-http", map[string]bool{"terminal_over_http": false}); rec.Code != http.StatusForbidden {
			t.Errorf("%s as a viewer = %d, want 403", method, rec.Code)
		}
	}
}
