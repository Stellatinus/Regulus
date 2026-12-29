package hub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/apt"
	"github.com/CodexCircle/Regulus/internal/auth"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// freshAptServer connects one agent with the given packages and refreshes its
// lists, so that an apply is allowed.
func freshAptServer(t *testing.T, box *aptBox) (*Hub, *api, string) {
	t.Helper()
	h := aptHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	runAptAgent(t, h, creds, box, true)
	waitApt(t, admin, "state", func(st AptStatus) bool { s, ok := serverOf(st, creds.AgentID); return ok && s.Reporting })
	if rec := admin.do("POST", "/api/updates/apt/refresh", map[string]any{"agents": []string{creds.AgentID}}); rec.Code != http.StatusAccepted {
		t.Fatalf("refresh: %d %s", rec.Code, rec.Body)
	}
	waitApt(t, admin, "the refresh", func(st AptStatus) bool { return runDone(st, RolloutDone) })
	return h, admin, creds.AgentID
}

func TestAptUpgradeSelectedUpgradesOnlyTheChosenPackages(t *testing.T) {
	t.Parallel()
	box := &aptBox{pending: []string{"libssl3:security", "openssh-server:security", "tzdata:normal"}}
	h, admin, id := freshAptServer(t, box)

	st := getApt(t, admin)
	if s, _ := serverOf(st, id); !s.Selectable {
		t.Fatalf("an agent of this release says it cannot upgrade chosen packages: %+v", s)
	}
	rec := admin.do("POST", "/api/updates/apt/apply", map[string]any{
		"agents": []string{id}, "scope": "selected", "confirm": true,
		"packages": map[string][]string{id: {"tzdata", "libssl3", "tzdata"}},
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	st = waitApt(t, admin, "the apply", func(st AptStatus) bool { return runDone(st, RolloutDone) && st.Run.Kind == AptKindApply })
	if st.Run.Scope != AptScopeSelected || st.Run.Servers[0].Status != AptDone || st.Run.Servers[0].Selected != 2 {
		t.Fatalf("run = %+v", st.Run)
	}
	// The helper was asked for exactly the two names, once each.
	box.mu.Lock()
	asked := box.asked
	box.mu.Unlock()
	if len(asked) != 1 || !slices.Equal(asked[0], []string{"libssl3", "tzdata"}) {
		t.Errorf("the helper was asked for %v", asked)
	}
	if got := strings.Join(box.operations(), ","); got != "apt.update,apt.upgrade_selected" {
		t.Errorf("operations = %s", got)
	}
	// The package that was not chosen is still upgradable.
	s, _ := serverOf(st, id)
	if s.Upgradable != 1 || s.Packages[0].Name != "openssh-server" {
		t.Errorf("server after = %+v", s)
	}

	// The audit log records that a chosen upgrade happened and how many
	// servers, and no package name anywhere (#711).
	entries, _ := h.auth.Audit(context.Background(), 100)
	started := false
	for _, e := range entries {
		text := fmt.Sprint(e.Event, e.Target, e.Detail, e.Code, e.Args)
		for _, name := range []string{"libssl3", "tzdata", "openssh-server"} {
			if strings.Contains(text, name) {
				t.Errorf("a package name is in the audit log: %s", text)
			}
		}
		if e.Event == EventAptApplyStarted && e.Code == auth.CodeAptApplySelected {
			started = true
		}
	}
	if !started {
		t.Error("the start of the chosen upgrade is not in the audit log with its own code")
	}
}

func TestAptUpgradeSelectedRefusals(t *testing.T) {
	t.Parallel()
	box := &aptBox{pending: []string{"libssl3:security", "tzdata:normal"}, held: 1}
	_, admin, id := freshAptServer(t, box)
	apply := func(scope string, pk map[string][]string, agents ...string) *httpResult {
		body := map[string]any{"agents": agents, "scope": scope, "confirm": true}
		if pk != nil {
			body["packages"] = pk
		}
		rec := admin.do("POST", "/api/updates/apt/apply", body)
		return &httpResult{rec.Code, rec.Body.String()}
	}
	for name, tc := range map[string]struct {
		res  *httpResult
		code int
		want string
	}{
		"a name that is not upgradable": {apply("selected", map[string][]string{id: {"curl"}}, id), 400, "apt_unknown_package"},
		"one bad name of two":           {apply("selected", map[string][]string{id: {"libssl3", "curl"}}, id), 400, "apt_unknown_package"},
		"regulus":                       {apply("selected", map[string][]string{id: {"regulus"}}, id), 400, "apt_unknown_package"},
		"an option":                     {apply("selected", map[string][]string{id: {"--force-yes"}}, id), 400, "apt_unknown_package"},
		"a shell":                       {apply("selected", map[string][]string{id: {"tzdata; reboot"}}, id), 400, "apt_unknown_package"},
		"the held package":              {apply("selected", map[string][]string{id: {"held-pkg"}}, id), 400, "apt_unknown_package"},
		"a server that is not chosen":   {apply("selected", map[string][]string{"other": {"tzdata"}}, id), 400, "apt_unknown_package"},
		"no names":                      {apply("selected", nil, id), 400, "apt_no_packages"},
		"an empty list":                 {apply("selected", map[string][]string{id: {}}, id), 400, "apt_no_packages"},
		"names with another scope":      {apply("all", map[string][]string{id: {"tzdata"}}, id), 400, "apt_scope"},
	} {
		if tc.res.code != tc.code || !strings.Contains(tc.res.body, tc.want) {
			t.Errorf("%s: %d %s, want %d %s", name, tc.res.code, tc.res.body, tc.code, tc.want)
		}
	}
	if got := strings.Join(box.operations(), ","); got != "apt.update" {
		t.Errorf("something other than the refresh ran: %s", got)
	}
	// The list of the server is not changed by a refused request.
	if s, _ := serverOf(getApt(t, admin), id); s.Upgradable != 2 {
		t.Errorf("server = %+v", s)
	}
}

type httpResult struct {
	code int
	body string
}

func TestAptUpgradeSelectedNeedsAnAgentThatCan(t *testing.T) {
	t.Parallel()
	h := aptHub(t)
	old := AgentInfo{ID: "old", Apt: &agentv1.AptState{Supported: true, Upgradable: 1, Packages: []*agentv1.AptPackage{{Name: "tzdata"}}}}
	_, err := h.checkSelectedPackages([]AgentInfo{old}, map[string][]string{"old": {"tzdata"}})
	var se *AptServerError
	if !errors.As(err, &se) || se.Code() != "apt_selection_unsupported" || !errors.Is(err, ErrAptServer) {
		t.Fatalf("err = %v", err)
	}
	old.Apt.Selectable = true
	got, err := h.checkSelectedPackages([]AgentInfo{old}, map[string][]string{"old": {"tzdata", "tzdata"}})
	if err != nil || !slices.Equal(got["old"], []string{"tzdata"}) {
		t.Fatalf("got %v, err %v", got, err)
	}
}

func TestAptProgressIsKeptWithTheRun(t *testing.T) {
	t.Parallel()
	box := &aptBox{pending: []string{"libssl3:security", "openssh-server:security", "zlib1g:security"}, slow: 250 * time.Millisecond}
	_, admin, id := freshAptServer(t, box)
	rec := admin.do("POST", "/api/updates/apt/apply", map[string]any{"agents": []string{id}, "scope": "security", "confirm": true})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	// While it works the page can see the package being installed, and the
	// ones that are done, without any other call.
	sawCurrent, sawDone := false, false
	waitFor(t, "the live progress", func() bool {
		st := getApt(t, admin)
		if st.Run == nil || st.Run.Kind != AptKindApply {
			return false
		}
		if p := st.Run.Servers[0].Progress; p != nil && st.Run.State == RolloutRunning {
			sawCurrent = sawCurrent || p.Current != ""
			sawDone = sawDone || len(p.Done) > 0
			if p.Total != 3 {
				t.Errorf("total = %d", p.Total)
			}
		}
		return sawCurrent && sawDone
	})
	st := waitApt(t, admin, "the end", func(st AptStatus) bool { return runDone(st, RolloutDone) && st.Run.Kind == AptKindApply })
	p := st.Run.Servers[0].Progress
	if p == nil || !p.Finished || len(p.Done) != 3 || p.Current != "" || p.Done[0] != "libssl3" {
		t.Fatalf("final progress = %+v", p)
	}
}

func TestAptRunWithoutProgressFromTheAgent(t *testing.T) {
	t.Parallel()
	// An agent that sends no progress (an older one, or a helper that cannot
	// say) leaves the field out; the run is as before.
	box := &aptBox{pending: []string{"libssl3:security"}}
	_, admin, id := freshAptServer(t, box)
	if rec := admin.do("POST", "/api/updates/apt/apply", map[string]any{"agents": []string{id}, "scope": "all", "confirm": true}); rec.Code != http.StatusAccepted {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	st := waitApt(t, admin, "the end", func(st AptStatus) bool { return runDone(st, RolloutDone) && st.Run.Kind == AptKindApply })
	if st.Run.Servers[0].Progress != nil {
		t.Errorf("progress = %+v", st.Run.Servers[0].Progress)
	}
}

func TestSanitizeAptProgress(t *testing.T) {
	t.Parallel()
	p := &agentv1.AptProgress{Current: "--bad", Done: []string{"ok", "a b", "x;y", "fine-1"}, Total: 1 << 30}
	if !sanitizeAptProgress(p) {
		t.Fatal("not accepted")
	}
	if p.Current != "" || !slices.Equal(p.Done, []string{"ok", "fine-1"}) || p.Total > 1<<20 {
		t.Errorf("progress = %v", p)
	}
	many := &agentv1.AptProgress{}
	for i := 0; i < apt.MaxProgressDone+50; i++ {
		many.Done = append(many.Done, "p")
	}
	sanitizeAptProgress(many)
	if len(many.Done) != apt.MaxProgressDone {
		t.Errorf("%d kept", len(many.Done))
	}
	if sanitizeAptProgress(nil) {
		t.Error("nil accepted")
	}
}
