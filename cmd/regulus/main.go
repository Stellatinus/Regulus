// Command regulus is the single Regulus executable. The role it plays is
// chosen with a subcommand; without one it opens the console. node-access
// turns SSH access for the dashboard's terminal on or off on the machine it
// runs on (root for enable and disable). Five subcommands are root helpers:
// update-apply (core updates), plugin-apply (install, update and remove a
// plugin of the Store), apt-apply (refresh and upgrade the operating
// system's packages, three fixed operations) and power-apply (restart or power
// off the machine, two fixed operations) and smart-read (read the S.M.A.R.T.
// health of the disks, one fixed read-only operation, only where the
// administrator turned it on), which systemd starts for the hub
// and which do nothing unless it left a request, and host-sync, which
// puts on the machine what this version needs outside the executable and runs
// after every update. `plugin check DIR` is for plugin authors: it runs the
// checks the hub makes on a plugin directory, and touches nothing.  `app check DIR` does the same for an app manifest (Regulus-Apps#21).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	// The time zone database inside the binary, used only where the system has
	// none, so a chosen zone never depends on the machine's tzdata (#865).
	_ "time/tzdata"

	"github.com/CodexCircle/Regulus/internal/config"
	"github.com/CodexCircle/Regulus/internal/hub"
	"github.com/CodexCircle/Regulus/internal/logging"
	"github.com/CodexCircle/Regulus/internal/sysmem"
	"github.com/CodexCircle/Regulus/internal/webui"
)

// version is overridden at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	repairExecMode() // #448: an older update helper may have left it 0700
	if len(os.Args) < 2 {
		os.Exit(runConsole(nil))
	}
	if isVersionArg(os.Args[1]) {
		printVersion(os.Stdout)
		return
	}
	// Flags of the console without its name: `regulus --no-tui`.
	if strings.HasPrefix(os.Args[1], "-") && os.Args[1] != "-h" && os.Args[1] != "--help" {
		os.Exit(runConsole(os.Args[1:]))
	}

	switch os.Args[1] {
	case "console":
		os.Exit(runConsole(os.Args[2:]))
	case "status":
		os.Exit(runStatus(os.Args[2:]))
	case "config":
		os.Exit(runConfig(os.Args[2:]))
	case "hub":
		os.Exit(runHub(os.Args[2:]))
	case "db":
		os.Exit(runDB(os.Args[2:]))
	case "backup":
		os.Exit(runBackup(os.Args[2:]))
	case "restore":
		os.Exit(runRestore(os.Args[2:]))
	case "agent":
		os.Exit(runAgent(os.Args[2:]))
	case "update-apply":
		os.Exit(runUpdateApply(os.Args[2:]))
	case "root-helper":
		os.Exit(runRootHelper(os.Args[2:]))
	case "plugin-apply":
		os.Exit(runPluginApply(os.Args[2:]))
	case "apt-apply":
		os.Exit(runAptApply(os.Args[2:]))
	case "apps-apply":
		os.Exit(runAppsApply(os.Args[2:]))
	case "power-apply":
		os.Exit(runPowerApply(os.Args[2:]))
	case "smart-read":
		os.Exit(runSmartRead(os.Args[2:]))
	case "plugin":
		os.Exit(runPlugin(os.Args[2:]))
	case "app":
		os.Exit(runApp(os.Args[2:]))
	case "automation":
		os.Exit(runAutomationCmd(os.Args[2:], os.Stdout, os.Stderr))
	case "host-sync":
		os.Exit(runHostSync(os.Args[2:]))
	case "doctor":
		os.Exit(runDoctor(os.Args[2:]))
	case "setup-network":
		os.Exit(runSetupNetwork(os.Args[2:]))
	case "node-access":
		os.Exit(runNodeAccess(os.Args[2:]))
	case "promote":
		os.Exit(runPromote(os.Args[2:]))
	case "verify-release":
		os.Exit(runVerifyRelease(os.Args[2:]))
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "regulus: unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

// isVersionArg tells whether the first argument asks for the version: the
// subcommand `version` and the usual flags `--version` and `-v` all do (#441).
func isVersionArg(a string) bool {
	return a == "version" || a == "--version" || a == "-v"
}

// printVersion prints the version on one line. packaging/update-recover.sh
// only checks that `regulus version` answers with something; keep it one line.
func printVersion(w io.Writer) {
	_, _ = fmt.Fprintln(w, version)
}

func usage() {
	fmt.Fprint(os.Stderr, `Usage: regulus <command> [flags]

Run 'regulus' alone to open the interactive console (it prints the status as
text when it is not run in a terminal, or with --no-tui).

Commands:
  console  the interactive console; see 'regulus console -h'
  status   print what the hub is doing; --json or --plain for scripts
  config   list, get and set the hub's settings (list|get|set|path)
  hub      run the hub (serves the dashboard); see 'regulus hub -h' for flags
  db       check the database settings (db check)
  backup   write an encrypted backup of the hub; see 'regulus backup -h'
  restore  restore a backup into an empty installation; see 'regulus restore -h'
  hub create-admin
           create the first admin from the terminal; see 'regulus hub create-admin -h'
  hub reset-admin
           regain access when the admin cannot log in; see 'regulus hub reset-admin -h'
  agent    run a remote agent that connects to a hub; see 'regulus agent -h'
           ('regulus agent set-hub HOST:PORT' points it at a new address of its hub)
  update-apply
           install the update the hub downloaded; systemd runs it as root
           (regulus-update.service), you do not need to
  plugin-apply
           install, update or remove the plugin the hub asked for; systemd runs it
           as root (regulus-plugin-apply.service), you do not need to
  apt-apply
           refresh or upgrade the operating system's packages, one of three fixed
           operations; systemd runs it as root (regulus-apt.service and
           regulus-agent-apt.service), you do not need to
  apps-apply
           install Docker, or install, start, stop or remove an app, one of seven
           fixed operations; systemd runs it as root (regulus-apps.service), you
           do not need to
  power-apply
           restart or power off this machine, one of two fixed operations;
           systemd runs it as root (regulus-power.service and
           regulus-agent-power.service), you do not need to
  smart-read
           read the S.M.A.R.T. health of this machine's disks, one fixed,
           read-only operation; systemd runs it as root (regulus-smart.service
           and regulus-agent-smart.service) once an administrator turned it on
           (docs/disk-health.md), you do not need to
  app      tools for app authors: 'regulus app check DIR' says whether an app
           manifest is one this Regulus accepts (--json for tools); 'regulus app map FILE'
           reads a Compose file into components, fields, notes, refusals and questions as JSON
  plugin   tools for plugin authors: 'regulus plugin check DIR' says whether a
           plugin directory is one this Regulus accepts (--json for tools)
  host-sync
           put on this machine what this version needs outside the executable
           (units, directories, settings); runs as root after every update, you
           do not need to
  doctor   inspect units, root-helper socket, permissions, Docker, DB, PKI and disk space (--json for tools)
  setup-network
           guided configuration for loopback, direct HTTPS, or reverse-proxy access
  node-access
           turn SSH access for the dashboard's terminal on or off on this server
           (enable|disable|status); see 'regulus node-access help'
  verify-release
           check the signature of a release's checksums.txt (install.sh runs it)
  version  print the version (also --version and -v)
`)
}

func runHub(args []string) int {
	if len(args) > 0 && args[0] == "reset-admin" {
		return runResetAdmin(args[1:])
	}
	if len(args) > 0 && args[0] == "create-admin" {
		return runCreateAdmin(args[1:])
	}
	cfg, err := config.Load(args, os.Getenv, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "regulus: %v\n", err)
		return 2
	}
	log, err := logging.New(cfg.Log, os.Stderr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "regulus: %v\n", err)
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info("starting hub", "version", version)
	// A soft memory limit from the machine, so a small board's garbage
	// collector does not let the heap grow to twice the live data (#601); an
	// explicit GOMEMLIMIT wins.
	if limit := sysmem.ApplyLimit(os.Getenv, sysmem.Total(), debug.SetMemoryLimit); limit > 0 {
		log.Info("memory limit set", "bytes", limit)
	}
	// The restore mode runs before every start, and the hub starts again in
	// this process after a restore asked for from the dashboard (#651).
	listen := func() (net.Listener, error) {
		ln, err := net.Listen("tcp", cfg.Listen)
		if err != nil {
			return nil, fmt.Errorf("cannot listen on %s: %w", cfg.Listen, err)
		}
		return ln, nil
	}
	if err := hub.RunWithRestore(ctx, cfg, log, webui.FS(), listen, nil, hub.WithVersion(version)); err != nil {
		log.Error("hub stopped", "err", err)
		return 1
	}
	return 0
}
