package e2e

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// This file stands in for systemd in the end-to-end test of an update: it runs
// the update helper the way regulus-update.service does and does what that
// helper asks systemd to do. The binaries are the published ones and are not
// told that they are under test (ENG-4): the only thing replaced is the
// `systemctl` command of the machine, found through PATH.

// fakeSystemctl answers the three commands the helper uses, for one unit only.
// A restart is left to the test, which runs the agent: the script asks for it
// with a file and waits until the test removes the file.
const fakeSystemctl = `#!/bin/sh
ctl=%q
echo "$*" >>"$ctl/calls"
case "$*" in
"is-active --quiet %[2]s") kill -0 "$(cat "$ctl/pid")" ;;
"restart %[2]s")
	touch "$ctl/restart"
	i=0
	while [ -e "$ctl/restart" ]; do
		i=$((i + 1))
		[ "$i" -lt 600 ] || exit 1
		sleep 0.1
	done
	;;
*) exit 1 ;;
esac
`

// A unit that does not exist, so that nothing of the machine is touched even if
// the real systemctl were reached.
const e2eUnit = "regulus-e2e-test.service"

// installBinary copies the executable src to dest.
func installBinary(t *testing.T, src, dest string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

// asRoot returns the start of a command line that runs as root: nothing when
// the test is root already, `sudo -n` on a CI runner or a machine that allows
// it without a password. It skips the test otherwise, but fails it in CI, where
// a skip would hide that no update was installed.
func asRoot(t *testing.T) []string {
	t.Helper()
	if os.Geteuid() == 0 {
		return nil
	}
	if err := exec.Command("sudo", "-n", "true").Run(); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("the update helper runs as root and sudo -n does not work here: %v", err)
		}
		t.Skipf("the update helper runs as root: run the test as root or with passwordless sudo (%v); the hand-over to the helper was checked, the installation was not", err)
	}
	return []string{"sudo", "-n"}
}

// installAsSystemd runs `update-apply --agent` of the installed (old) binary as
// root until it ends, restarting the agent ag when it asks systemctl to. It
// returns the agent that is running afterwards. Everything the helper writes is
// under dir or agentDir. It does not run `update-apply --recover`, which the
// unit runs next and which brings the real machine up to date.
func installAsSystemd(t *testing.T, dir, installed, agentDir string, ag *proc, agentEnv []string, agentArgs ...string) *proc {
	t.Helper()
	root := asRoot(t)
	ctl := filepath.Join(dir, "systemd")
	stateDir := filepath.Join(dir, "state")
	if err := os.MkdirAll(ctl, 0o755); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(fakeSystemctl, ctl, e2eUnit)
	if err := os.WriteFile(filepath.Join(ctl, "systemctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	writePID := func(p *proc) {
		if err := os.WriteFile(filepath.Join(ctl, "pid"), []byte(strconv.Itoa(p.cmd.Process.Pid)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writePID(ag)
	if root != nil {
		// What root made there cannot be removed by the test's own user.
		t.Cleanup(func() { _ = exec.Command("sudo", "-n", "rm", "-rf", stateDir).Run() })
	}

	// sudo drops the environment, so it is given again through env: the PATH
	// with the fake systemctl first, and what this machine needs to reach the
	// Sigstore trust root.
	line := append(root, "env", "PATH="+ctl+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy", "SSL_CERT_FILE"} {
		if v := os.Getenv(k); v != "" {
			line = append(line, k+"="+v)
		}
	}
	line = append(line, installed, "update-apply", "--agent",
		"--data-dir", agentDir, "--state-dir", stateDir, "--binary", installed,
		"--unit", e2eUnit, "--policy", filepath.Join(dir, "update-policy.yaml"))
	logPath := filepath.Join(dir, "update-apply.log")
	f, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, line[0], line[1:]...)
	cmd.Env = filteredEnv()
	cmd.Stdout, cmd.Stderr = f, f
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	restarts := 0
	request := filepath.Join(ctl, "restart")
	for {
		if _, err := os.Stat(request); err == nil {
			ag.stop(t)
			restarts++
			ag = startEnv(t, installed, filepath.Join(dir, fmt.Sprintf("agent-restart-%d.log", restarts)), agentEnv, agentArgs...)
			writePID(ag)
			if err := os.Remove(request); err != nil {
				t.Fatal(err)
			}
		}
		select {
		case err := <-done:
			out, _ := os.ReadFile(logPath)
			if err != nil {
				t.Fatalf("update-apply: %v\n%s", err, out)
			}
			calls, _ := os.ReadFile(filepath.Join(ctl, "calls"))
			if restarts != 1 || !strings.Contains(string(calls), "is-active") {
				t.Fatalf("the helper restarted the service %d times, want once and a health check: %s\n%s", restarts, calls, out)
			}
			return ag
		case <-time.After(100 * time.Millisecond):
		}
	}
}
