package nodeaccess

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// State is what Status reports. It reads only; it works without root.
type State struct {
	// Enabled is true when the authorized key file exists and is not empty:
	// the same test the agent reports to the hub.
	Enabled  bool   `json:"enabled"`
	Username string `json:"username"`
	// Reason says in one sentence why access is on, off or incomplete.
	Reason string `json:"reason"`
	// Problems lists what is missing on a node where it is on.
	Problems       []string `json:"problems,omitempty"`
	UserExists     bool     `json:"user_exists"`
	DropIn         bool     `json:"dropin"`
	Sudo           bool     `json:"sudo"`
	SshdInstalled  bool     `json:"sshd_installed"`
	SshdRunning    bool     `json:"sshd_running"`
	Port           int      `json:"port"`
	HandoffPending bool     `json:"handoff_pending"`
}

// Values of SshdState.
const (
	SshdMissing = "missing"
	SshdStopped = "stopped"
	SshdRunning = "running"
)

// SshdState says whether the OpenSSH server the terminal needs is installed
// and running on the machine: SshdMissing, SshdStopped or SshdRunning. It reads
// only, and works without root.
func SshdState(ctx context.Context, h Host) string {
	if _, ok := sshdBinary(h); !ok {
		return SshdMissing
	}
	if running, _ := sshdState(ctx, h); !running {
		return SshdStopped
	}
	return SshdRunning
}

// Status reports whether SSH access is on and in what shape.
func Status(ctx context.Context, h Host, opts Options) State {
	opts = withDefaults(opts)
	root := strings.TrimSuffix(h.Path("/"), "/")
	st := State{Username: Username, Port: SSHPort(root)}
	st.Enabled = AccessEnabled(p(h, AuthorizedKeysPath))
	st.UserExists = userExists(ctx, h)
	st.DropIn = fileIs(p(h, DropInPath), dropInContent)
	_, serr := os.Stat(p(h, SudoersPath))
	st.Sudo = serr == nil
	_, st.SshdInstalled = sshdBinary(h)
	if st.SshdInstalled {
		st.SshdRunning, _ = sshdState(ctx, h)
	}
	if opts.AgentDataDir != "" {
		_, err := os.Stat(filepath.Join(p(h, opts.AgentDataDir), HandoffFile))
		st.HandoffPending = err == nil
	}

	if !st.Enabled {
		st.Reason = "off: there is no key in " + AuthorizedKeysPath + ", so SSH access was never turned on here, or was turned off"
		switch {
		case !st.SshdInstalled:
			st.Reason += ". sshd is not installed, which it needs"
		case !st.SshdRunning:
			st.Reason += ". sshd is not running, which it needs"
		}
		return st
	}
	if !st.UserExists {
		st.Problems = append(st.Problems, "the user "+Username+" does not exist")
	}
	if !st.DropIn {
		st.Problems = append(st.Problems, DropInPath+" is missing or differs from what this version writes (regulus host-sync, or enabling again, restores it)")
	}
	if !st.SshdInstalled {
		st.Problems = append(st.Problems, "sshd is not installed")
	} else if !st.SshdRunning {
		st.Problems = append(st.Problems, "sshd is not running")
	}
	sudo := "without sudo"
	if st.Sudo {
		sudo = "with a sudo rule in " + SudoersPath
	}
	if len(st.Problems) == 0 {
		st.Reason = fmt.Sprintf("on: the account %s logs in with a key only, %s, through sshd on port %d", Username, sudo, st.Port)
	} else {
		st.Reason = "on, but not working: " + strings.Join(st.Problems, "; ")
	}
	return st
}
