package agent

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CodexCircle/Regulus/internal/roothelper"
	"github.com/CodexCircle/Regulus/internal/smart"
)

// unifiedHelper serves srv on a new socket.
func unifiedHelper(t *testing.T, register func(*roothelper.Server)) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "h.sock")
	srv := roothelper.NewServer(roothelper.Options{SocketPath: sock, AllowedUIDs: []uint32{uint32(os.Getuid())}})
	register(srv)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.Serve(ctx, ln) }()
	return sock
}

func TestSmartFallsBackToThePathUnit(t *testing.T) {
	for name, allowed := range map[string]func(*roothelper.Server){
		"refused": func(s *roothelper.Server) {
			smart.RegisterHelperOps(s, smart.HelperConfig{Allowed: func(string) bool { return false }})
		},
		"older helper": func(*roothelper.Server) {},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSmartRig(t, true)
			r.a.opts.Smart.HelperSocket = unifiedHelper(t, allowed)
			if rep := r.a.readSmart(context.Background()); rep.GetState() != smartNotGranted || !strings.Contains(rep.GetMessage(), "smart: true") {
				t.Fatalf("nothing takes the request: report = %v", rep)
			}
			r.helper(t, map[string]string{"sda": readFixture(t, "sata-hdd.json")}, fakeSmartctl(t))
			if rep := r.a.readSmart(context.Background()); rep.GetState() != smartOK || len(rep.GetDisks()) != 1 {
				t.Fatalf("path unit: report = %v", rep)
			}
		})
	}
}

// A real disk's output is larger than the size of a request.
func TestSmartReadsALargeResultFromTheUnifiedHelper(t *testing.T) {
	r := newSmartRig(t, false)
	out := strings.Replace(readFixture(t, "sata-hdd.json"), "{", `{"padding":"`+strings.Repeat("x", 200<<10)+`",`, 1)
	r.a.opts.Smart.Role = "hub"
	r.a.opts.Smart.HelperSocket = unifiedHelper(t, func(s *roothelper.Server) {
		smart.RegisterHelperOps(s, smart.HelperConfig{
			HubDataDir: t.TempDir(), AgentDataDir: "/nonexistent", SysBlock: r.sysBlock,
			Smartctl: fakeSmartctl(t), Run: fixedRunner{"sda": out},
			Allowed: func(role string) bool { return role == "hub" },
		})
	})
	rep := r.a.readSmart(context.Background())
	if rep.GetState() != smartOK || len(rep.GetDisks()) != 1 {
		t.Fatalf("state = %q %q", rep.GetState(), rep.GetMessage())
	}
}
