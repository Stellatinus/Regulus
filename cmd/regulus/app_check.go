package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/CodexCircle/Regulus/internal/apps"
)

// runApp is `regulus app <subcommand>` (`check` and `map`).
func runApp(args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "check":
			return appCheckCmd(args[1:], os.Stdout, os.Stderr)
		case "map":
			return appMapCmd(args[1:], os.Stdin, os.Stdout, os.Stderr)
		case "prune-images":
			return appPruneImagesCmd(args[1:], os.Stdout, os.Stderr)
		case "backup":
			return appBackupCmd(args[1:], os.Stdout, os.Stderr)
		case "restore":
			return appRestoreCmd(args[1:], os.Stdout, os.Stderr)
		case "import-compose":
			return appImportComposeCmd(args[1:], os.Stdin, os.Stdout, os.Stderr)
		}
	}
	_, _ = fmt.Fprint(os.Stderr, "Usage: regulus app <check|map|prune-images|backup|restore|import-compose> [flags] ...\n\n"+
		"check           say whether the manifest of an app is one this Regulus would accept\n"+
		"map             read a Compose file and print components, fields, notes, refusals and questions as JSON\n"+
		"prune-images    remove unused Docker images not referenced by active apps\n"+
		"backup          back up declared app volumes with integrity checksums\n"+
		"restore         verify and restore an app volume backup\n"+
		"import-compose  map a Portainer/Compose stack to an x-regulus manifest with ECO-3 checks\n")
	return 2
}

// appCheckResult is what `regulus app check --json` prints.
type appCheckResult struct {
	OK       bool           `json:"ok"`
	Path     string         `json:"path"`
	ID       string         `json:"id,omitempty"`
	Findings []apps.Finding `json:"findings"`
	Summary  apps.Summary   `json:"summary"`
}

// appCheckCmd is `regulus app check`: it runs apps.Parse, the validator a hub
// runs before it installs an app, on one manifest, so that the repository of the
// apps does not copy the rules (Regulus-Apps#21). The argument is a file or a
// directory with an app.yaml in it. It reads the file and nothing else, touches
// nothing and needs no privileges. It exits 0 when the manifest is accepted
// (warnings are printed), 1 when it is refused, 2 on a wrong command line.
func appCheckCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("app check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the result as JSON, with the finding codes, for tools")
	custom := fs.Bool("custom", false, "check as an administrator's own Compose file instead of a catalog manifest")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, "Usage: regulus app check [flags] DIR|FILE\n\n"+
			"Reads DIR/app.yaml (or FILE) with the validator of this Regulus, the one a hub\n"+
			"runs before it installs an app. Prints every finding with its code; exits 1 when\n"+
			"one of them refuses the manifest.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	path := fs.Arg(0)
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		path = filepath.Join(path, "app.yaml")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus: %v\n", err)
		return 1
	}
	mode := apps.Official
	if *custom {
		mode = apps.Custom
	}
	chk := apps.Parse(data, mode, "")
	res := appCheckResult{OK: chk.OK(), Path: path, ID: chk.ID, Findings: chk.Findings, Summary: chk.Summary}
	if res.Findings == nil {
		res.Findings = []apps.Finding{}
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
	} else {
		for _, f := range res.Findings {
			_, _ = fmt.Fprintf(stderr, "%s: %s [%s]: %s\n", path, f.Level, f.Code, f.Message)
		}
		if res.OK {
			_, _ = fmt.Fprintf(stdout, "ok: %s (%s)\n", path, res.ID)
		}
	}
	if !res.OK {
		return 1
	}
	return 0
}
