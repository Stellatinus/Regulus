package plugin

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A plugin in another module, which can import only what is public, builds
// against the SDK module (sdk/) and passes the identity check of the runtime
// (#463). Go refuses an `internal` import from another module, so this fails
// the day the SDK or the contract falls back under internal/.
//
// The throw-away module uses a `replace` to this checkout, as a plugin author
// would to try an unreleased SDK; a released one is pinned with a version
// (docs/plugins/writing-a-plugin.md).
func TestAPluginInAnotherModuleRunsAgainstThePublicSDK(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
	}
	sdkDir, err := filepath.Abs(filepath.Join("..", "..", "sdk"))
	if err != nil {
		t.Fatal(err)
	}
	goSum, err := os.ReadFile(filepath.Join(sdkDir, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}

	src := t.TempDir() // the plugin's own repository
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(src, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", `module example.com/outside

go 1.27.0

require github.com/Stellatinus/Regulus/sdk v0.0.0

replace github.com/Stellatinus/Regulus/sdk => `+sdkDir+`
`)
	write("go.sum", string(goSum))
	write("main.go", `// Command outside is a plugin that lives outside the Regulus module.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/Stellatinus/Regulus/sdk"
)

func main() {
	p := sdk.Plugin{ID: "outside", Version: "0.1.0", APIVersion: 1}
	if err := sdk.Serve(context.Background(), p, nil); err != nil {
		fmt.Fprintln(os.Stderr, "outside:", err)
		os.Exit(1)
	}
}
`)

	root := t.TempDir()
	dir := filepath.Join(root, "outside")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, dir, `id: outside
version: 0.1.0
name: Outside
api: 1
components:
  hub:
    command: bin/outside
`)
	build := exec.Command("go", "build", "-o", filepath.Join(dir, "bin", "outside"), ".")
	build.Dir = src
	// Offline and without a workspace: only what the go.sum above names.
	build.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off", "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building a plugin in another module: %v\n%s", err, out)
	}

	rs := startSupervisor(t, root, func(s *Supervisor) { s.Role = RoleHub })
	waitFor(t, "the outside plugin to run", func() bool { return rs.state("outside").State == StateRunning })
	time.Sleep(200 * time.Millisecond) // a few health checks
	if st := rs.state("outside"); st.State != StateRunning || st.Restarts != 0 || st.Version != "0.1.0" {
		t.Errorf("status = %+v", st)
	}
}
