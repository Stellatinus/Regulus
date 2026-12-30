package hub

import (
	"context"
	"encoding/json"
	"errors"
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
	t.Parallel()
	h := startRemoteHub(t, WithAgentIntervals(2*time.Second, 2*time.Second))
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
	t.Parallel()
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

type dockerReady struct{}

func (dockerReady) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	if name == "docker" && len(args) > 0 {
		switch args[0] {
		case "--version":
			return []byte("Docker version 27.3.1, build ce12230\n"), nil
		case "compose":
			return []byte("2.29.7\n"), nil
		}
	}
	return nil, os.ErrNotExist
}

func TestRemoteAppsImmediateStateAddressAndUpdate(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	creds := enrollNew(t, h, "node-b")

	data, appsDir, units := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(units, "regulus-agent-apps.path"), []byte("[Path]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	osr := filepath.Join(t.TempDir(), "os-release")
	if err := os.WriteFile(osr, []byte("ID=ubuntu\nPRETTY_NAME=\"Ubuntu 24.04\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := update.WriteControl(filepath.Join(appsDir, "status.json"), apps.Status{
		Runtime: apps.Runtime{Installed: true, Compose: true, Running: true, Ready: true, Version: "27.0.0"},
		Apps:    []apps.AppStatus{{State: apps.State{ID: "ntfy", Version: "0.1.0", Source: "regulus-apps"}, Status: "running"}},
		At:      time.Now().UTC(),
	}, 0o644); err != nil {
		t.Fatal(err)
	}
	var staged []string
	var stagedMu sync.Mutex
	svc := &apps.Service{
		DataDir: data, AppsDir: appsDir, Runner: dockerReady{}, OSRelease: osr,
		UnitDirs: []string{units}, Unit: "regulus-agent-apps.path", Poll: 5 * time.Millisecond,
		StageApp: func(_ string, id, ver string, _, _, _ []byte) error {
			stagedMu.Lock()
			defer stagedMu.Unlock()
			staged = append(staged, id+"@"+ver)
			return nil
		},
	}
	helper := &fakeNodeHelper{}
	helper.serve(t, apps.Dir(data), func(r apps.Request) apps.Result {
		switch r.Op {
		case apps.OpRemove:
			_ = update.WriteControl(filepath.Join(appsDir, "status.json"), apps.Status{
				Runtime: apps.Runtime{Installed: true, Compose: true, Running: true, Ready: true},
				Apps:    []apps.AppStatus{}, At: time.Now().UTC(),
			}, 0o644)
			return apps.Result{Outcome: apps.OutcomeDone}
		case apps.OpUpdate:
			return apps.Result{Outcome: apps.OutcomeDone}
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
		// Deliberately long Every so any state update MUST come from immediate heartbeat (#896).
		_ = agent.Run(ctx, conn, agent.Options{
			Version: "9.9.9", ID: creds.AgentID, Log: quiet(),
			Apps:       agent.AppsOptions{Service: svc, Every: time.Hour},
			MinBackoff: 20 * time.Millisecond, MaxBackoff: 50 * time.Millisecond,
		})
		_ = conn.Close()
	}()
	t.Cleanup(func() { cancel(); <-done })

	a := newAPI(t, h, auth.RoleAdmin)
	a.handler = NewHandler(Deps{UI: fstest.MapFS{}, Agents: h, Layouts: h, Log: quiet(), Auth: h.auth, Apps: h, AppsPolicy: h})
	node := "?node=" + creds.AgentID

	var ov apps.Overview
	waitFor(t, "initial node-b apps report", func() bool {
		rec := a.do("GET", "/api/apps"+node, nil)
		ov = apps.Overview{}
		_ = json.Unmarshal(rec.Body.Bytes(), &ov)
		return rec.Code == http.StatusOK && len(ov.Apps) == 1
	})
	if ov.Address == "" {
		t.Errorf("expected non-empty remote Address (#893), got %+v", ov)
	}
	// Fleet summary shows ntfy installed on node-b (#892).
	sum := h.AppsInstallSummary(context.Background())
	if inst := sum.ByApp["ntfy"]; len(inst) != 1 || inst[0].Node != creds.AgentID || inst[0].Version != "0.1.0" {
		t.Fatalf("AppsInstallSummary = %+v", sum)
	}

	// Send UpdateCatalog remotely and confirm helper receives staged package (#807, #805).
	raw, err := os.ReadFile(filepath.Join("..", "apps", "testdata", "ntfy-app.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	v2 := strings.Replace(string(raw), "version: 0.1.0-alpha.1", "version: 0.2.0", 1)
	rm, err := h.AppsFor(context.Background(), creds.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rm.UpdateCatalog(context.Background(), "admin", apps.CatalogPackage{
		ID: "ntfy", Source: "regulus-apps", Version: "0.2.0", Manifest: v2,
		IndexJSON: []byte("{}"), IndexBundle: []byte("{}"), PackageTGZ: []byte("tgz"),
	}); err != nil {
		t.Fatalf("remote UpdateCatalog: %v", err)
	}
	stagedMu.Lock()
	gotStaged := append([]string(nil), staged...)
	stagedMu.Unlock()
	if len(gotStaged) != 1 || gotStaged[0] != "ntfy@0.2.0" {
		t.Errorf("remote staged = %v, want [ntfy@0.2.0]", gotStaged)
	}

	// Remove app and check GET immediately without waiting (#896).
	proof(t, a)
	if rec := a.do("DELETE", "/api/apps/ntfy"+node, struct{}{}); rec.Code != http.StatusOK {
		t.Fatalf("remote delete = %d %s", rec.Code, rec.Body)
	}
	rec := a.do("GET", "/api/apps"+node, nil)
	ov = apps.Overview{}
	_ = json.Unmarshal(rec.Body.Bytes(), &ov)
	if len(ov.Apps) != 0 {
		t.Fatalf("stale apps after remote remove (#896): %+v", ov.Apps)
	}
}

func TestRemoteAppsMultipleInstancesAndOldAgentRefusal(t *testing.T) {
	t.Parallel()
	h := startRemoteHub(t)
	creds := enrollNew(t, h, "node-inst")

	data, appsDir, units := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(units, "regulus-agent-apps.path"), []byte("[Path]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	osr := filepath.Join(t.TempDir(), "os-release")
	if err := os.WriteFile(osr, []byte("ID=ubuntu\nPRETTY_NAME=\"Ubuntu 24.04\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := update.WriteControl(filepath.Join(appsDir, "status.json"), apps.Status{
		Runtime: apps.Runtime{Installed: true, Compose: true, Running: true, Ready: true, Version: "27.0.0"},
		At:      time.Now().UTC(),
	}, 0o644); err != nil {
		t.Fatal(err)
	}

	var gotReqs []apps.Request
	var reqMu sync.Mutex
	svc := &apps.Service{
		DataDir: data, AppsDir: appsDir, Runner: dockerReady{}, OSRelease: osr,
		UnitDirs: []string{units}, Unit: "regulus-agent-apps.path", Poll: 5 * time.Millisecond,
		StageApp: func(_ string, _, _ string, _, _, _ []byte) error { return nil },
	}
	helper := &fakeNodeHelper{}
	helper.serve(t, apps.Dir(data), func(r apps.Request) apps.Result {
		reqMu.Lock()
		gotReqs = append(gotReqs, r)
		reqMu.Unlock()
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
		_ = agent.Run(ctx, conn, agent.Options{
			Version: "9.9.9", ID: creds.AgentID, Log: quiet(),
			Apps:       agent.AppsOptions{Service: svc, Every: time.Hour},
			MinBackoff: 20 * time.Millisecond, MaxBackoff: 50 * time.Millisecond,
		})
		_ = conn.Close()
	}()
	t.Cleanup(func() { cancel(); <-done })

	deadline := time.Now().Add(5 * time.Second)
	for {
		h.agents.mu.Lock()
		sess := h.agents.sessions[creds.AgentID]
		var ready bool
		if sess != nil {
			ready = sess.info.Apps != nil && sess.info.Apps.Helper == "ready" && sess.info.SupportsAppInstance
		}
		h.agents.mu.Unlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for agent with SupportsAppInstance")
		}
		time.Sleep(10 * time.Millisecond)
	}

	rm, err := h.AppsFor(context.Background(), creds.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("..", "apps", "testdata", "ntfy-app.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rm.InstallCatalogPackage(context.Background(), "admin", apps.CatalogPackage{
		ID: "ntfy", Instance: "ntfy-kids", Source: "regulus-apps", Version: "0.1.0-alpha.1",
		Manifest: string(raw), IndexJSON: []byte("{}"), IndexBundle: []byte("{}"), PackageTGZ: []byte("tgz"),
	}); err != nil {
		t.Fatalf("remote InstallCatalogPackage with instance: %v", err)
	}

	reqMu.Lock()
	defer reqMu.Unlock()
	if len(gotReqs) != 1 || gotReqs[0].App != "ntfy" || gotReqs[0].Instance != "ntfy-kids" {
		t.Fatalf("remote requests = %+v, want App=ntfy Instance=ntfy-kids", gotReqs)
	}

	// Simulate an older agent without SupportsAppInstance (UPD-2): must refuse.
	h.agents.mu.Lock()
	if sess := h.agents.sessions[creds.AgentID]; sess != nil {
		sess.info.SupportsAppInstance = false
	}
	h.agents.mu.Unlock()
	_, err = rm.InstallCatalogPackage(context.Background(), "admin", apps.CatalogPackage{
		ID: "ntfy", Instance: "ntfy-other", Source: "regulus-apps", Version: "0.1.0-alpha.1",
		Manifest: string(raw), IndexJSON: []byte("{}"), IndexBundle: []byte("{}"), PackageTGZ: []byte("tgz"),
	})
	var ae *apps.Error
	if !errors.As(err, &ae) || ae.Code != apps.ErrInstanceNodeUnsupported {
		t.Fatalf("old agent err = %v, want %s", err, apps.ErrInstanceNodeUnsupported)
	}
}
