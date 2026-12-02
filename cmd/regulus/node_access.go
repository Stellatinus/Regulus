package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/CodexCircle/Regulus/internal/nodeaccess"
)

// runNodeAccess implements `regulus node-access enable|disable|status`: the
// local switch of SSH access for the dashboard's terminal on this node. enable
// and disable change users, sshd and sudo, so they need root; status does not.
func runNodeAccess(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return nodeAccessCommand(ctx, args, nodeaccess.RealHost(), os.Stdout, os.Stderr)
}

const nodeAccessUsage = `Usage: regulus node-access <enable|disable|status> [flags]

SSH access for the dashboard's terminal on THIS server. It is off until you turn
it on here; nothing the hub sends can turn it on.

  enable   create the account regulus-ssh (key login only, sudo without a
           password unless --no-sudo), generate its key, and let sshd accept it.
           The private key goes to the hub, through the agent, and is deleted
           from this server. Needs root. Flags: --no-sudo, --rotate
  disable  remove the key, the sshd and sudo settings, and lock the account
           (--purge deletes it). Needs root.
  status   say whether it is on and why (--json for scripts). Needs no root.

Flags of all three: --agent-data-dir DIR (default: found from the agent's
configuration), --agent-user USER (default regulus).
`

func nodeAccessCommand(ctx context.Context, args []string, h nodeaccess.Host, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stderr, nodeAccessUsage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	sub := args[0]
	fs := flag.NewFlagSet("node-access "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o nodeaccess.Options
	var dataDir string
	var jsonOut bool
	fs.StringVar(&dataDir, "agent-data-dir", "", "the agent's data directory, where the key is handed over (default: from the agent's configuration)")
	fs.StringVar(&o.AgentUser, "agent-user", nodeaccess.DefaultAgentUser, "the user the agent runs as")
	switch sub {
	case "enable":
		fs.BoolVar(&o.NoSudo, "no-sudo", false, "do not give the account sudo")
		fs.BoolVar(&o.Rotate, "rotate", false, "make a new key even if access is already on")
	case "disable":
		fs.BoolVar(&o.Purge, "purge", false, "delete the account and its home instead of locking it")
	case "status":
		fs.BoolVar(&jsonOut, "json", false, "print JSON")
	default:
		_, _ = fmt.Fprintf(stderr, "regulus: unknown node-access command %q\n\n%s", sub, nodeAccessUsage)
		return 2
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "regulus: node-access %s takes no argument, got %q\n", sub, fs.Arg(0))
		return 2
	}
	o.AgentDataDir = dataDir
	if o.AgentDataDir == "" {
		o.AgentDataDir = nodeaccess.DetectAgentDataDir(h)
	}

	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	switch sub {
	case "enable":
		res, err := nodeaccess.Enable(ctx, h, o)
		return reportNodeAccess(stdout, stderr, res, err, enableDone(o, res))
	case "disable":
		res, err := nodeaccess.Disable(ctx, h, o)
		return reportNodeAccess(stdout, stderr, res, err, "SSH access is off on this server.")
	}
	st := nodeaccess.Status(ctx, h, o)
	if jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(st); err != nil {
			return 1
		}
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "SSH access: %s\n", st.Reason)
	if st.HandoffPending {
		_, _ = fmt.Fprintln(stdout, "The key is waiting to be handed over: the agent sends it to the hub when it connects.")
	}
	return 0
}

func enableDone(o nodeaccess.Options, res nodeaccess.Result) string {
	var b strings.Builder
	if res.KeyHandedOff {
		b.WriteString("SSH access is on. The private key was handed to the agent, which sends it to the hub and then deletes it from this server; this server keeps only the public key.\n")
	} else {
		b.WriteString("SSH access is on. The key was kept (use --rotate for a new one).\n")
	}
	if o.NoSudo {
		b.WriteString("The account has no sudo (--no-sudo).")
	} else {
		b.WriteString("The account regulus-ssh can use sudo without a password: whoever holds the hub's key for this server is root here. Turn it off with: sudo regulus node-access disable")
	}
	return b.String()
}

func reportNodeAccess(stdout, stderr io.Writer, res nodeaccess.Result, err error, done string) int {
	for _, c := range res.Changes {
		_, _ = fmt.Fprintf(stdout, "regulus: node-access: %s\n", c)
	}
	for _, w := range res.Warnings {
		_, _ = fmt.Fprintf(stderr, "regulus: node-access: warning: %s\n", w)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, done)
	return 0
}
