package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/CodexCircle/Regulus/internal/agent"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/inventory"
)

// runInventoryAgent connects a remote agent whose inventory reads a fake
// machine with the given host name. inv false is an agent without the
// inventory, as an older one.
func fakeMachine(t *testing.T, hostname string) string {
	t.Helper()
	root := t.TempDir()
	for p, c := range map[string]string{
		"/etc/passwd":                     "root:x:0:0::/root:/bin/sh\n",
		"/etc/shadow":                     "root:$6$NEVERSENT$:1::::::\n",
		"/proc/sys/kernel/hostname":       hostname + "\n",
		"/proc/sys/kernel/random/boot_id": "boot\n",
	} {
		full := filepath.Join(root, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func runInventoryAgent(t *testing.T, h *Hub, creds *agent.Credentials, root string, inv bool) (stop func()) {
	t.Helper()
	conn, err := creds.Dial(h.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	o := agent.Options{Version: "9.9.9", ID: creds.AgentID, Log: quiet(), MinBackoff: 20 * time.Millisecond, MaxBackoff: 50 * time.Millisecond}
	if inv {
		o.Inventory = agent.InventoryOptions{Enabled: true, Collector: &inventory.Collector{Root: root, Now: time.Now}}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = agent.Run(ctx, conn, o)
		_ = conn.Close()
	}()
	var once bool
	stop = func() {
		if !once {
			once = true
			cancel()
			<-done
		}
	}
	t.Cleanup(stop)
	return stop
}

type inventoryAnswer struct {
	InventoryBody
	Snap struct {
		Trigger string `json:"trigger"`
		Network struct {
			Hostname string `json:"hostname"`
		} `json:"network"`
	} `json:"-"`
}

func getInventory(t *testing.T, a *api, method, id string) (int, inventoryAnswer) {
	t.Helper()
	var body any
	if method == "POST" {
		body = map[string]any{}
	}
	path := "/api/agents/" + id + "/inventory"
	if method == "POST" {
		path += "/refresh"
	}
	rec := a.do(method, path, body)
	var out inventoryAnswer
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out.InventoryBody); err != nil {
			t.Fatalf("%s: %v", rec.Body, err)
		}
		if len(out.Snapshot) > 0 && string(out.Snapshot) != "null" {
			if err := json.Unmarshal(out.Snapshot, &out.Snap); err != nil {
				t.Fatal(err)
			}
		}
	} else {
		var e struct{ Code string }
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		out.State = e.Code
	}
	return rec.Code, out
}

func TestInventoryIsKeptServedOfflineAndAudited(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "web1")
	machine := fakeMachine(t, "web1-host")
	stop := runInventoryAgent(t, h, creds, machine, true)

	// The header comes, the hub has nothing stored, so it asks for a snapshot.
	var got inventoryAnswer
	waitFor(t, "the first inventory", func() bool {
		code, a := getInventory(t, admin, "GET", creds.AgentID)
		got = a
		return code == http.StatusOK && a.Snap.Network.Hostname == "web1-host"
	})
	if got.State != InventoryReported || !got.CanRefresh || !got.Connected || got.CollectedAt == nil || got.InventoryVersion != inventory.Version {
		t.Fatalf("first: %+v", got.InventoryBody)
	}
	if strings.Contains(string(got.Snapshot), "NEVERSENT") {
		t.Fatal("the snapshot carries the shadow file")
	}
	first := *got.ReceivedAt

	code, ref := getInventory(t, admin, "POST", creds.AgentID)
	if code != http.StatusOK || ref.Snap.Trigger != "request" || !ref.ReceivedAt.After(first) {
		t.Fatalf("refresh: %d %+v", code, ref.InventoryBody)
	}

	// Offline: the stored snapshot is served, and a refresh is refused.
	stop()
	waitFor(t, "the agent to go", func() bool {
		_, ok := h.agentInfo(creds.AgentID)
		return !ok
	})
	waitFor(t, "the snapshot to be written", func() bool {
		code, a := getInventory(t, admin, "GET", creds.AgentID)
		return code == http.StatusOK && a.State == InventoryOffline && a.Snap.Network.Hostname == "web1-host" && a.Snap.Trigger == "request"
	})
	if code, a := getInventory(t, admin, "POST", creds.AgentID); code != http.StatusConflict || a.State != codeInventoryOffline {
		t.Fatalf("offline refresh: %d %+v", code, a)
	}
	if code, _ := getInventory(t, admin, "GET", "agent-nobody"); code != http.StatusNotFound {
		t.Fatalf("unknown server: %d", code)
	}

	// Back with the same machine: the fingerprint matches and nothing new is
	// asked for.
	_, before := getInventory(t, admin, "GET", creds.AgentID)
	runInventoryAgent(t, h, creds, machine, true)
	waitFor(t, "the agent to report again", func() bool {
		_, a := getInventory(t, admin, "GET", creds.AgentID)
		return a.State == InventoryReported
	})
	time.Sleep(300 * time.Millisecond)
	if _, after := getInventory(t, admin, "GET", creds.AgentID); !after.ReceivedAt.Equal(*before.ReceivedAt) {
		t.Errorf("an unchanged machine was asked again: %v then %v", before.ReceivedAt, after.ReceivedAt)
	}

	entries, err := h.auth.Audit(context.Background(), 200)
	if err != nil {
		t.Fatal(err)
	}
	reads, refreshes := 0, map[string]bool{}
	for _, e := range entries {
		if e.Target != creds.AgentID || e.Actor != "admin" {
			continue
		}
		switch e.Event {
		case auth.EventInventoryRead:
			reads++
		case auth.EventInventoryRefresh:
			refreshes[e.Args["outcome"]] = true
		}
	}
	if reads == 0 || !refreshes["ok"] || !refreshes["offline"] {
		t.Errorf("audit: %d reads, refreshes %v", reads, refreshes)
	}
}

func TestAnOlderAgentIsNotReported(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	admin := newAPI(t, h, auth.RoleAdmin)
	creds := enrollNew(t, h, "old")
	runInventoryAgent(t, h, creds, fakeMachine(t, "old"), false)
	waitFor(t, "the agent", func() bool {
		info, ok := h.agentInfo(creds.AgentID)
		return ok && !info.LastHeartbeat.IsZero()
	})
	code, a := getInventory(t, admin, "GET", creds.AgentID)
	if code != http.StatusOK || a.State != InventoryNotReported || a.CanRefresh || string(a.Snapshot) != "null" {
		t.Fatalf("old agent: %d %+v %s", code, a.InventoryBody, a.Snapshot)
	}
	if code, a := getInventory(t, admin, "POST", creds.AgentID); code != http.StatusConflict || a.State != codeInventoryUnsupported {
		t.Fatalf("old agent refresh: %d %+v", code, a)
	}
}

// Only inventory.system sees the inventory: not the viewer, not the operator
// (who keeps inventory.read for the disks), and a role with that permission
// alone sees exactly it.
func TestInventoryNeedsInventorySystem(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	ctx := context.Background()
	admin, _, _, err := h.auth.Setup(ctx, h.auth.SetupToken(), "admin", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.auth.CreateRole(ctx, admin, "inventory-only", "", []string{auth.PermInventorySystem}); err != nil {
		t.Fatal(err)
	}
	as := func(username string, role auth.Role) *api {
		t.Helper()
		if _, err := h.auth.CreateUser(ctx, admin, username, "correct horse battery", role); err != nil {
			t.Fatal(err)
		}
		_, session, _, err := h.auth.Login(ctx, "1.1.1.1", username, "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		return &api{t: t, handler: NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Log: quiet(), Auth: h.auth, Fleet: h, Disks: h, Inventory: h, Certificates: h}), cookie: &http.Cookie{Name: auth.CookieName, Value: session}}
	}
	creds := enrollNew(t, h, "web1")
	path := "/api/agents/" + creds.AgentID + "/inventory"
	for _, tc := range []struct {
		who  *api
		want int
	}{
		{as("viewer1", auth.RoleViewer), http.StatusForbidden},
		{as("operator1", auth.RoleOperator), http.StatusForbidden},
		{as("inv1", "inventory-only"), http.StatusOK},
	} {
		if rec := tc.who.do("GET", path, nil); rec.Code != tc.want {
			t.Errorf("GET: %d, want %d (%s)", rec.Code, tc.want, rec.Body)
		}
		if rec := tc.who.do("POST", path+"/refresh", map[string]any{}); tc.want == http.StatusForbidden && rec.Code != http.StatusForbidden {
			t.Errorf("POST: %d", rec.Code)
		}
	}
	only := as("inv2", "inventory-only")
	for _, p := range []string{"/api/agents", "/api/agents/" + creds.AgentID + "/disks"} {
		if rec := only.do("GET", p, nil); rec.Code != http.StatusForbidden {
			t.Errorf("inventory-only on %s: %d", p, rec.Code)
		}
	}
}

func TestInventoryRoutesWithoutControl(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	inventoryRoutes{}.get(rec, httptest.NewRequest("GET", "/api/agents/x/inventory", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), codeInventoryUnavailable) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
