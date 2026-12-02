package main

// node_access_console.go: the hooks that let the consoles (hub and agent) show
// and change SSH access of this server. Reading is `nodeaccess.Status`, which
// needs no root. Changing runs `regulus node-access enable|disable`: directly
// when the console already runs as root, through `sudo -n` otherwise (the
// console owns the terminal, so sudo cannot ask for a password; when it would,
// the message says which command to run by hand).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/CodexCircle/Regulus/internal/console"
	"github.com/CodexCircle/Regulus/internal/nodeaccess"
)

func sshStateHook(ctx context.Context) console.SSHState {
	h := nodeaccess.RealHost()
	st := nodeaccess.Status(ctx, h, nodeaccess.Options{AgentDataDir: nodeaccess.DetectAgentDataDir(h)})
	return console.SSHState{Enabled: st.Enabled, Problem: strings.Join(st.Problems, "; ")}
}

// nodeAccessSwitchCommand is the command that turns SSH access on or off.
func nodeAccessSwitchCommand(euid int, exe string, on bool) (string, []string) {
	sub := "disable"
	if on {
		sub = "enable"
	}
	if euid == 0 {
		return exe, []string{"node-access", sub}
	}
	return "sudo", []string{"-n", exe, "node-access", sub}
}

func sshSwitchHook(ctx context.Context, on bool) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		exe = "regulus"
	}
	name, args := nodeAccessSwitchCommand(os.Geteuid(), exe, on)
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &out, &out
	runErr := cmd.Run()
	text := strings.TrimSpace(out.String())
	if runErr == nil {
		return text, nil
	}
	if name == "sudo" && (sudoRefused(text) || errors.Is(runErr, exec.ErrNotFound)) {
		sub := "disable"
		if on {
			sub = "enable"
		}
		return text, fmt.Errorf("sudo cannot run this without a password here: run in a shell: sudo regulus node-access %s", sub)
	}
	return text, runErr
}

// sudoRefused reports whether sudo -n said it needs a password or does not
// allow the user, as opposed to the command itself failing.
func sudoRefused(out string) bool {
	for _, s := range []string{"a password is required", "a terminal is required", "may not run sudo", "not in the sudoers", "is not allowed to execute"} {
		if strings.Contains(out, s) {
			return true
		}
	}
	return false
}
