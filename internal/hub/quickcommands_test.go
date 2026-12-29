package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/CodexCircle/Regulus/internal/auth"
)

// quickClient is a logged-in user of the quick commands API.
type quickClient struct {
	t       *testing.T
	handler http.Handler
	cookie  *http.Cookie
	userID  int64
}

func (c *quickClient) do(method, body string) *httptest.ResponseRecorder {
	c.t.Helper()
	r := httptest.NewRequest(method, "/api/me/quick-commands", strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if c.cookie != nil {
		r.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, r)
	return rec
}

func (c *quickClient) list() []QuickCommand {
	c.t.Helper()
	rec := c.do("GET", "")
	var out quickCommandsJSON
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		c.t.Fatalf("GET: status = %d, body = %s", rec.Code, rec.Body)
	}
	return out.Commands
}

// quickUsers makes an admin (who has every permission), a second admin-made
// operator that has none of terminal.open (the built-in operator does not
// have it) and a viewer.
func quickUsers(t *testing.T) (h *Hub, admin, other, viewer *quickClient) {
	t.Helper()
	h = startHub(t)
	ctx := context.Background()
	root, _, _, err := h.auth.Setup(ctx, h.auth.SetupToken(), "admin", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Layouts: h, QuickCommands: h, Log: quiet(), Auth: h.auth})
	as := func(username string, role auth.Role) *quickClient {
		t.Helper()
		u, err := h.auth.CreateUser(ctx, root, username, "correct horse battery", role)
		if err != nil {
			t.Fatal(err)
		}
		_, session, _, err := h.auth.Login(ctx, "1.1.1.1", username, "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		return &quickClient{t: t, handler: handler, cookie: &http.Cookie{Name: auth.CookieName, Value: session}, userID: u.ID}
	}
	return h, as("alice", auth.RoleAdmin), as("bob", auth.RoleAdmin), as("vic", auth.RoleViewer)
}

func TestQuickCommandsSeededOnceThenEditable(t *testing.T) {
	t.Parallel()
	_, alice, _, _ := quickUsers(t)
	first := alice.list()
	if len(first) != 8 {
		t.Fatalf("default set has %d commands, want 8", len(first))
	}
	for i, want := range []string{"uname -a", "uptime", "df -h", "free -h", "systemctl --failed", "ls -la", "clear"} {
		if first[i].Name != want || len(first[i].Steps) != 1 || first[i].Steps[0].Command != want || !first[i].StopOnError || first[i].ID == "" {
			t.Errorf("default %d = %+v", i, first[i])
		}
	}
	up := first[7]
	if up.Name != "Update system" || len(up.Steps) != 2 || up.Steps[0].Command != "sudo apt update" || up.Steps[1].Command != "sudo apt upgrade -y" {
		t.Errorf("update chain = %+v", up)
	}
	// Seeded once: the second read has the same ids.
	again := alice.list()
	for i := range first {
		if again[i].ID != first[i].ID {
			t.Fatalf("second read re-seeded: %+v vs %+v", again[i], first[i])
		}
	}
	// Deleting everything stays deleted.
	if rec := alice.do("PUT", `{"commands":[]}`); rec.Code != http.StatusOK {
		t.Fatalf("PUT empty: %d %s", rec.Code, rec.Body)
	}
	if got := alice.list(); len(got) != 0 {
		t.Fatalf("emptied list came back with %d commands", len(got))
	}
}

func TestQuickCommandsReportResult(t *testing.T) {
	t.Parallel()
	h, alice, _, _ := quickUsers(t)
	first := alice.list()
	if !first[0].ReportResult {
		t.Errorf("a default command must report its result: %+v", first[0])
	}

	// Off is saved, and Stop on error cannot be on without a report.
	rec := alice.do("PUT", `{"commands":[{"name":"plain","steps":[{"command":"read x"}],"report_result":false,"stop_on_error":true}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT off: %d %s", rec.Code, rec.Body)
	}
	got := alice.list()
	if len(got) != 1 || got[0].ReportResult || got[0].StopOnError {
		t.Fatalf("saved = %+v, want report_result false and stop_on_error false", got)
	}

	// A PUT that does not send the field keeps the behaviour of an older
	// dashboard: report on, stop on error on.
	rec = alice.do("PUT", `{"commands":[{"name":"reports","steps":[{"command":"ls"}]}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT default: %d %s", rec.Code, rec.Body)
	}
	got = alice.list()
	if len(got) != 1 || !got[0].ReportResult || !got[0].StopOnError {
		t.Fatalf("default = %+v, want report_result true and stop_on_error true", got)
	}

	// A row written without the column (the migration's default) reports.
	if _, err := h.store.Write.Exec(`INSERT INTO terminal_quick_commands (user_id, id, position, name, steps_json, stop_on_error, updated_at) VALUES (?, 'old', 5, 'old', '[{"command":"ls"}]', 1, '2026-12-10T00:00:00Z')`, alice.userID); err != nil {
		t.Fatal(err)
	}
	for _, c := range alice.list() {
		if c.ID == "old" && !c.ReportResult {
			t.Errorf("a row from before the column does not report: %+v", c)
		}
	}
}

func TestQuickCommandsReplaceSemantics(t *testing.T) {
	t.Parallel()
	_, alice, _, _ := quickUsers(t)
	first := alice.list()
	keep := first[2] // df -h
	body, _ := json.Marshal(map[string]any{"commands": []any{
		map[string]any{"name": "new one", "steps": []any{map[string]string{"command": "id"}}},
		map[string]any{"id": keep.ID, "name": "disk", "steps": []any{map[string]string{"command": "df -h"}}, "stop_on_error": false},
		map[string]any{"id": "forged", "name": "chain", "steps": []any{map[string]string{"command": "a"}, map[string]string{"command": "b"}}},
	}})
	rec := alice.do("PUT", string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body)
	}
	got := alice.list()
	if len(got) != 3 {
		t.Fatalf("%d commands after replace, want 3: %+v", len(got), got)
	}
	if got[0].Name != "new one" || got[1].Name != "disk" || got[2].Name != "chain" {
		t.Errorf("order not kept: %+v", got)
	}
	if got[0].ID == "" || !got[0].StopOnError {
		t.Errorf("new item: id %q, stop_on_error %v (default true)", got[0].ID, got[0].StopOnError)
	}
	if got[1].ID != keep.ID || got[1].StopOnError {
		t.Errorf("existing id not kept or stop_on_error not false: %+v", got[1])
	}
	if got[2].ID == "forged" || got[2].ID == "" || len(got[2].Steps) != 2 {
		t.Errorf("unknown id was kept: %+v", got[2])
	}
	var put quickCommandsJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &put); err != nil || len(put.Commands) != 3 || put.Commands[0].ID != got[0].ID {
		t.Errorf("PUT answer is not the stored list: %s", rec.Body)
	}
}

func TestQuickCommandsValidation(t *testing.T) {
	t.Parallel()
	_, alice, _, _ := quickUsers(t)
	step := func(c string) string { b, _ := json.Marshal(c); return `{"command":` + string(b) + `}` }
	one := func(name string, steps ...string) string {
		n, _ := json.Marshal(name)
		return `{"name":` + string(n) + `,"steps":[` + strings.Join(steps, ",") + `]}`
	}
	list := func(items ...string) string { return `{"commands":[` + strings.Join(items, ",") + `]}` }
	many := func(n int) string {
		items := make([]string, n)
		for i := range items {
			items[i] = one("c", step("ls"))
		}
		return list(items...)
	}
	steps := func(n int) []string {
		s := make([]string, n)
		for i := range s {
			s[i] = step("ls")
		}
		return s
	}
	for name, tc := range map[string]struct {
		body string
		want int
	}{
		"50 commands":        {many(50), http.StatusOK},
		"51 commands":        {many(51), http.StatusBadRequest},
		"name 60":            {list(one(strings.Repeat("n", 60), step("ls"))), http.StatusOK},
		"name 61":            {list(one(strings.Repeat("n", 61), step("ls"))), http.StatusBadRequest},
		"name 60 multibyte":  {list(one(strings.Repeat("è", 60), step("ls"))), http.StatusOK},
		"empty name":         {list(one("", step("ls"))), http.StatusBadRequest},
		"blank name":         {list(one("  ", step("ls"))), http.StatusBadRequest},
		"no steps":           {list(one("x")), http.StatusBadRequest},
		"20 steps":           {list(one("x", steps(20)...)), http.StatusOK},
		"21 steps":           {list(one("x", steps(21)...)), http.StatusBadRequest},
		"command 1000":       {list(one("x", step(strings.Repeat("a", 1000)))), http.StatusOK},
		"command 1001":       {list(one("x", step(strings.Repeat("a", 1001)))), http.StatusBadRequest},
		"empty command":      {list(one("x", step(""))), http.StatusBadRequest},
		"newline":            {list(one("x", step("ls\nrm -rf /"))), http.StatusBadRequest},
		"carriage return":    {list(one("x", step("ls\r"))), http.StatusBadRequest},
		"NUL":                {list(one("x", step("ls\x00"))), http.StatusBadRequest},
		"duplicate id":       {`{"commands":[{"id":"a","name":"x","steps":[{"command":"ls"}]},{"id":"a","name":"y","steps":[{"command":"ls"}]}]}`, http.StatusBadRequest},
		"commands missing":   {`{}`, http.StatusBadRequest},
		"commands null":      {`{"commands":null}`, http.StatusBadRequest},
		"unknown field":      {`{"commands":[],"x":1}`, http.StatusBadRequest},
		"unknown item field": {`{"commands":[{"name":"x","steps":[{"command":"ls"}],"x":1}]}`, http.StatusBadRequest},
		"not json":           {`nope`, http.StatusBadRequest},
		"over 64 KiB":        {list(one("x", step(strings.Repeat("a", 70<<10)))), http.StatusRequestEntityTooLarge},
	} {
		if rec := alice.do("PUT", tc.body); rec.Code != tc.want {
			t.Errorf("%s: status = %d, want %d (%s)", name, rec.Code, tc.want, strings.TrimSpace(rec.Body.String()))
		}
	}
	// A refused request changes nothing.
	if rec := alice.do("PUT", list(one("keep", step("ls")))); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := alice.do("PUT", list(one("ok", step("ls")), one("", step("ls")))); rec.Code != http.StatusBadRequest {
		t.Fatal(rec.Body)
	}
	if got := alice.list(); len(got) != 1 || got[0].Name != "keep" {
		t.Errorf("stored list after a refusal: %+v", got)
	}
}

func TestQuickCommandsArePerUser(t *testing.T) {
	t.Parallel()
	_, alice, bob, _ := quickUsers(t)
	alice.list()
	if rec := alice.do("PUT", `{"commands":[{"name":"mine","steps":[{"command":"whoami"}]}]}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	// Bob has his own default set, untouched by Alice's edit.
	if got := bob.list(); len(got) != 8 {
		t.Fatalf("bob sees %d commands, want his own 8 defaults", len(got))
	}
	if got := alice.list(); len(got) != 1 || got[0].Name != "mine" {
		t.Fatalf("alice sees %+v", got)
	}
	// Bob sending Alice's id does not reach her command: he gets a new id.
	aliceID := alice.list()[0].ID
	if rec := bob.do("PUT", `{"commands":[{"id":"`+aliceID+`","name":"b","steps":[{"command":"id"}]}]}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if got := bob.list(); got[0].ID == aliceID {
		t.Error("bob reused alice's id")
	}
	if got := alice.list(); got[0].Name != "mine" {
		t.Errorf("alice's command changed: %+v", got)
	}
}

func TestQuickCommandsNeedALoginAndThePermission(t *testing.T) {
	t.Parallel()
	h, alice, _, vic := quickUsers(t)
	anon := &quickClient{t: t, handler: alice.handler}
	for _, m := range []string{"GET", "PUT"} {
		if rec := anon.do(m, `{"commands":[]}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s without a login: status = %d, want 401", m, rec.Code)
		}
		// A viewer has no terminal.open.
		if rec := vic.do(m, `{"commands":[]}`); rec.Code != http.StatusForbidden {
			t.Errorf("%s without terminal.open: status = %d, want 403", m, rec.Code)
		}
	}
	// Nothing was saved for the viewer.
	var n int
	if err := h.store.Read.QueryRow(`SELECT COUNT(*) FROM terminal_quick_commands WHERE user_id = ?`, vic.userID).Scan(&n); err != nil || n != 0 {
		t.Errorf("rows for the refused user = %d (%v)", n, err)
	}
	// A write needs JSON and a same-origin request, as the other PUTs do.
	r := httptest.NewRequest("PUT", "/api/me/quick-commands", strings.NewReader(`{"commands":[]}`))
	r.AddCookie(alice.cookie)
	rec := httptest.NewRecorder()
	alice.handler.ServeHTTP(rec, r)
	if rec.Code == http.StatusOK {
		t.Errorf("PUT without Content-Type was accepted")
	}
}

func TestQuickCommandsGoWithTheUser(t *testing.T) {
	t.Parallel()
	h, alice, bob, _ := quickUsers(t)
	alice.list()
	bob.list()
	if _, err := h.db.Exec(`DELETE FROM users WHERE id = ?`, alice.userID); err != nil {
		t.Fatal(err)
	}
	var a, b int
	_ = h.store.Read.QueryRow(`SELECT COUNT(*) FROM terminal_quick_commands WHERE user_id = ?`, alice.userID).Scan(&a)
	_ = h.store.Read.QueryRow(`SELECT COUNT(*) FROM terminal_quick_commands WHERE user_id = ?`, bob.userID).Scan(&b)
	if a != 0 || b == 0 {
		t.Errorf("after deleting alice: her rows = %d (want 0), bob's = %d (want > 0)", a, b)
	}
}
