package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/CodexCircle/Regulus/internal/agent"
	"github.com/CodexCircle/Regulus/internal/apps"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/update"
)

// noDocker is a runner that finds no program: the node has no Docker.
type noDocker struct{}

func (noDocker) Run(context.Context, string, ...string) ([]byte, error) {
	return nil, os.ErrNotExist
}

// fakeNodeHelper plays the root helper of a node: it takes the request the
// agent left and writes the result that fn gives.
type fakeNodeHelper struct {
	mu   sync.Mutex
	reqs []apps.Request
}

func (f *fakeNodeHelper) serve(t *testing.T, dir string, fn func(apps.Request) apps.Result) {
	t.Helper()
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
			}
			var req apps.Request
			if present, valid := update.TakeControl(filepath.Join(dir, "request.json"), &req); !present || !valid {
				continue
			}
			f.mu.Lock()
			f.reqs = append(f.reqs, req)
			f.mu.Unlock()
			res := fn(req)
			res.ID, res.Op = req.ID, req.Op
			_ = update.WriteControl(filepath.Join(dir, "result.json"), res, 0o644)
		}
	}()
}

func (f *fakeNodeHelper) seen() []apps.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]apps.Request(nil), f.reqs...)
}

func TestAppsOnARemoteNode(t *testing.T) {
	h := startRemoteHub(t)
	creds := enrollNew(t, h, "node-a")

	data, units := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(units, "regulus-agent-apps.path"), []byte("[Path]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	osr := filepath.Join(t.TempDir(), "os-release")
	if err := os.WriteFile(osr, []byte("ID=ubuntu\nVERSION_ID=\"24.04\"\nPRETTY_NAME=\"Ubuntu 24.04\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := &apps.Service{DataDir: data, AppsDir: t.TempDir(), Runner: noDocker{}, OSRelease: osr, UnitDirs: []string{units}, Unit: "regulus-agent-apps.path", Poll: 5 * time.Millisecond}
	helper := &fakeNodeHelper{}
	helper.serve(t, apps.Dir(data), func(r apps.Request) apps.Result {
		if r.Op == apps.OpRefresh {
			return apps.Result{Outcome: apps.OutcomeFailed, Code: apps.CodeNotSupported, Message: "no", Args: map[string]string{"k": "v"}, Output: "boom"}
		}
		return apps.Result{Outcome: apps.OutcomeDone}
	})
	conn, err := creds.Dial(h.AgentAddr())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = agent.Run(ctx, conn, agent.Options{Version: "9.9.9", ID: creds.AgentID, Log: quiet(), Apps: agent.AppsOptions{Service: svc, Every: 50 * time.Millisecond}, MinBackoff: 20 * time.Millisecond, MaxBackoff: 50 * time.Millisecond})
		_ = conn.Close()
	}()
	t.Cleanup(func() { cancel(); <-done })

	a := newAPI(t, h, auth.RoleAdmin)
	a.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth, Apps: h})
	node := "?node=" + creds.AgentID

	var ov apps.Overview
	waitFor(t, "the node's apps state", func() bool {
		rec := a.do("GET", "/api/apps"+node, nil)
		ov = apps.Overview{}
		_ = json.Unmarshal(rec.Body.Bytes(), &ov)
		return rec.Code == http.StatusOK && ov.Helper == "ready"
	})
	if ov.Runtime.Installed || !ov.Runtime.Install.Supported || ov.Runtime.Install.Manager != "apt" {
		t.Fatalf("the node's runtime = %+v", ov.Runtime)
	}

	proof(t, a)
	if rec := a.do("POST", "/api/apps/runtime/install"+node, nil); rec.Code != http.StatusOK {
		t.Fatalf("runtime install on the node: %d %s", rec.Code, rec.Body)
	}
	if got := helper.seen(); len(got) != 1 || got[0].Op != apps.OpRuntimeInstall {
		t.Fatalf("the node's helper got %+v", got)
	}

	// The hub kept how the install of the runtime ended, so a page opened now
	// (a reload, another browser) can say it (#796).
	rec := a.do("GET", "/api/apps"+node, nil)
	var after apps.Overview
	_ = json.Unmarshal(rec.Body.Bytes(), &after)
	if after.RuntimeOp == nil || after.RuntimeOp.State != apps.OpStateDone || after.RuntimeOp.Op != apps.OpRuntimeInstall {
		t.Errorf("runtime_op after the install = %+v", after.RuntimeOp)
	}

	// One answer says what every connected node has, from what each reported,
	// and asks no helper (#795).
	rec = a.do("GET", "/api/apps/runtimes", nil)
	var all struct{ Nodes []AppsNodeRuntime }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &all) != nil {
		t.Fatalf("runtimes: %d %s", rec.Code, rec.Body)
	}
	var found *AppsNodeRuntime
	for i := range all.Nodes {
		if all.Nodes[i].ID == creds.AgentID {
			found = &all.Nodes[i]
		}
	}
	if found == nil || !found.Known || found.Runtime.Installed || !found.Runtime.Install.Supported || found.ReportedAt == nil {
		t.Fatalf("the node's summary = %+v (all: %s)", found, rec.Body)
	}
	if got := helper.seen(); len(got) != 1 {
		t.Errorf("listing the runtimes woke the node's helper: %+v", got)
	}

	// The node has no Docker (the fake runner), so the hub refuses an install
	// before it asks.
	rec = a.do("POST", "/api/apps/custom"+node, map[string]string{"name": "demo", "compose": "name: demo\nservices:\n  x:\n    image: ghcr.io/x/y@sha256:" + strings.Repeat("a", 64) + "\n"})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"runtime_missing"`) {
		t.Fatalf("install without Docker on the node: %d %s", rec.Code, rec.Body)
	}

	// A helper that refuses comes back with its code, arguments and output.
	rec = a.do("POST", "/api/apps/refresh"+node, nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"helper_code":"`+apps.CodeNotSupported+`"`) || !strings.Contains(rec.Body.String(), `"output":"boom"`) {
		t.Fatalf("a refused refresh on the node: %d %s", rec.Code, rec.Body)
	}

	// Unknown nodes.
	if rec := a.do("GET", "/api/apps?node=ghost", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown node: %d", rec.Code)
	}
}

func TestRemoteAppsOverviewSaysWhyThereIsNone(t *testing.T) {
	h := startRemoteHub(t)
	if got := h.remoteAppsOverview("nobody").Helper; got != apps.ErrNodeOffline {
		t.Fatalf("offline node: %q", got)
	}
	svc, err := h.AppsFor(context.Background(), "nobody")
	if err == nil && svc != nil {
		if _, err := svc.Start(context.Background(), "admin", "x"); !apps.IsCode(err, apps.ErrNodeOffline) {
			t.Fatalf("Start on an offline node: %v", err)
		}
	}
}
