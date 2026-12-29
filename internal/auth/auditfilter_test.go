package auth

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
)

func seedAudit(t *testing.T, s *Service) {
	t.Helper()
	ctx := WithClient(context.Background(), Client{Remote: "203.0.113.7"})
	s.audit(ctx, "alice", EventLoginFailed, "", "")
	s.audit(ctx, "alice", "user_created", "bob", "")
	s.audit(ctx, "carol", "agent_revoked", "web_1", "100% sure")
	s.audit(ctx, "carol", "plugin_installed", "demo", "")
	s.audit(ctx, "dave", "something_new", "x", "")
	s.audit(ctx, "dave", "reauthenticated", "", "")
}

func TestAuditFilterReachesEntriesBeyondThePage(t *testing.T) {
	t.Parallel()
	s := newService(t)
	ctx := context.Background()
	seedAudit(t, s)
	for range 150 { // newer entries that push the old ones out of a page of 100
		s.audit(ctx, "zed", "session_revoked", "zed", "")
	}
	all, err := s.AuditFiltered(ctx, AuditFilter{}, 100)
	if err != nil || len(all) != 100 {
		t.Fatalf("page = %d, %v", len(all), err)
	}
	for _, e := range all {
		if e.Actor == "alice" {
			t.Fatal("test setup: the old entries should be out of the first page")
		}
	}
	cases := []struct {
		name string
		f    AuditFilter
		want int
	}{
		{"actor", AuditFilter{Actor: "alice"}, 2},
		{"group accounts", AuditFilter{Group: AuditGroupAccounts}, 1},
		{"group nodes", AuditFilter{Group: AuditGroupNodes}, 1},
		{"group plugins", AuditFilter{Group: AuditGroupPlugins}, 1},
		{"group other", AuditFilter{Group: AuditGroupOther}, 1},
		{"group security", AuditFilter{Group: AuditGroupSecurity, Actor: "dave"}, 1},
		{"text in event", AuditFilter{Query: "PLUGIN_inst"}, 1},
		{"text in target", AuditFilter{Query: "web_1"}, 1},
		{"text in address", AuditFilter{Query: "203.0.113"}, 6},
		{"percent is literal", AuditFilter{Query: "100%"}, 1},
		{"underscore is literal", AuditFilter{Query: "web_1"}, 1},
		{"underscore is not a wildcard", AuditFilter{Query: "web-1"}, 0},
		{"percent alone", AuditFilter{Query: "%"}, 1},
		{"text and group", AuditFilter{Query: "alice", Group: AuditGroupAccounts}, 1},
		// The dashboard sends the events whose translated text matched (#654).
		{"events alone", AuditFilter{Events: []string{"agent_revoked", "plugin_installed"}}, 2},
		{"events or text", AuditFilter{Query: "bob", Events: []string{"plugin_installed"}}, 2},
		{"events and an account", AuditFilter{Actor: "carol", Events: []string{"agent_revoked", "user_created"}}, 1},
		{"an event nobody wrote", AuditFilter{Events: []string{"never_happened"}}, 0},
	}
	for _, c := range cases {
		got, err := s.AuditFiltered(ctx, c.f, 500)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if c.name == "text in address" { // the 150 later entries have no address
			c.want = 6
		}
		if len(got) != c.want {
			t.Errorf("%s: %d entries, want %d", c.name, len(got), c.want)
		}
	}
}

func TestAuditFilterPagesWithBefore(t *testing.T) {
	t.Parallel()
	s := newService(t)
	ctx := context.Background()
	for range 25 {
		s.audit(ctx, "a", "user_created", "", "")
	}
	var seen []int64
	var before int64
	for {
		page, err := s.AuditFiltered(ctx, AuditFilter{Before: before, Group: AuditGroupAccounts}, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range page {
			seen = append(seen, e.ID)
		}
		if len(page) < 10 {
			break
		}
		before = page[len(page)-1].ID
	}
	if len(seen) != 25 {
		t.Fatalf("paged %d entries, want 25", len(seen))
	}
	for i := 1; i < len(seen); i++ {
		if seen[i] >= seen[i-1] {
			t.Fatalf("ids not strictly decreasing: %v", seen)
		}
	}
}

func TestAuditEndpointFilters(t *testing.T) {
	t.Parallel()
	s := newService(t)
	seedAudit(t, s)
	setup(t, s)
	c := newClient(t, s)
	loginAs(t, c, "admin", goodPassword)
	for _, tc := range []struct {
		query string
		code  int
		count int
	}{
		{"actor=carol", 200, 2},
		{"group=nodes", 200, 1},
		{"q=reauth&limit=5", 200, 1},
		{"group=bogus", 400, 0},
		{"before=abc", 400, 0},
		{"before=0", 400, 0},
		{"event=agent_revoked&event=user_created", 200, 2},
		{"event=Not%20A%20Name", 400, 0},
		{"event=", 400, 0},
		{"event=" + strings.Repeat("a", 65), 400, 0},
	} {
		rec := c.do("GET", "/api/audit?"+tc.query, nil)
		if rec.Code != tc.code {
			t.Errorf("%s: status %d, want %d (%s)", tc.query, rec.Code, tc.code, rec.Body)
			continue
		}
		if tc.code == 200 && strings.Count(rec.Body.String(), `"event"`) < tc.count {
			t.Errorf("%s: %s", tc.query, rec.Body)
		}
	}
}

// The dashboard draws the groups with its own copy of the rules
// (dashboard/src/auditGroups.ts). It must say what the hub filters by.
func TestAuditGroupRulesEqualTheDashboardCopy(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("../../dashboard/src/auditGroups.ts")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`\["(\w+)", /\^\(([^)]*)\)/\]`)
	matches := re.FindAllStringSubmatch(string(src), -1)
	if len(matches) != len(auditGroupRules) {
		t.Fatalf("auditGroups.ts has %d rules, the hub has %d", len(matches), len(auditGroupRules))
	}
	for i, m := range matches {
		r := auditGroupRules[i]
		if m[1] != r.group {
			t.Errorf("rule %d: dashboard group %q, hub %q", i, m[1], r.group)
		}
		var prefixes, exact []string
		for _, alt := range strings.Split(m[2], "|") {
			if name, ok := strings.CutSuffix(alt, "$"); ok {
				exact = append(exact, name)
			} else {
				prefixes = append(prefixes, alt)
			}
		}
		if strings.Join(prefixes, ",") != strings.Join(r.prefixes, ",") || strings.Join(exact, ",") != strings.Join(r.exact, ",") {
			t.Errorf("rule %q differs: dashboard %v %v, hub %v %v", r.group, prefixes, exact, r.prefixes, r.exact)
		}
	}
}

// Every event the hub names falls in the group the SQL filter gives it.
func TestAuditGroupSQLAgreesWithAuditGroupOf(t *testing.T) {
	t.Parallel()
	s := newService(t)
	ctx := context.Background()
	events := []string{"login_failed", "login", "password_changed", "reauthenticated", "reauthenticated_x", "setup", "setup_done",
		"user_created", "role_deleted", "agent_revoked", "agents_listener", "enroll_failed", "update_applied", "alert_opened",
		"plugin_installed", "automation_run", "backup_created", "whatever", "a_b", "userX"}
	for _, e := range events {
		s.audit(ctx, "x", e, "", "")
	}
	for _, g := range AuditGroups {
		got, err := s.AuditFiltered(ctx, AuditFilter{Group: g}, 500)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, e := range events {
			if AuditGroupOf(e) == g {
				n++
			}
		}
		if len(got) != n {
			t.Errorf("group %s: SQL %d, Go %d", g, len(got), n)
		}
		for _, e := range got {
			if AuditGroupOf(e.Event) != g {
				t.Errorf("group %s returned %q", g, e.Event)
			}
		}
	}
}
