package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/CodexCircle/Regulus/internal/plugin"
)

// runPlugin is `regulus plugin <subcommand>`; the only one is `check`.
func runPlugin(args []string) int {
	if len(args) > 0 && args[0] == "check" {
		return pluginCheckCmd(args[1:], version, os.Stdout, os.Stderr)
	}
	_, _ = fmt.Fprint(os.Stderr, "Usage: regulus plugin check [flags] DIR\n\n"+
		"check  say whether the plugin in DIR is one this Regulus would accept\n")
	return 2
}

// pluginCheckResult is what `regulus plugin check --json` prints.
type pluginCheckResult struct {
	OK      bool   `json:"ok"`
	Dir     string `json:"dir"`
	ID      string `json:"id,omitempty"`
	Version string `json:"version,omitempty"`
	Regulus string `json:"regulus,omitempty"`
	Key     string `json:"key,omitempty"`
	Error   string `json:"error,omitempty"`
}

// pluginCheckCmd is `regulus plugin check`: it runs plugin.Check, the checks a
// hub or an agent makes before it runs a plugin, on one directory, so that
// the repository of a plugin does not copy the rules of the manifest. It
// exits 0 when the plugin is accepted, 1 with the first problem (and the key it
// is about) when it is not, and 2 on a wrong command line. It touches nothing
// and needs no privileges.
func pluginCheckCmd(args []string, coreVersion string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("plugin check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the result as JSON, for tools")
	core := fs.String("regulus", coreVersion, "the Regulus version to check `api` and `requires` against (a development build accepts any range)")
	built := fs.Bool("built", false, "also require that the component programs exist (a source tree has none yet)")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, "Usage: regulus plugin check [flags] DIR\n\n"+
			"Reads DIR/plugin.yaml with the parser of this Regulus and checks what a hub or an\n"+
			"agent checks before it runs the plugin: the keys, the api and requires ranges,\n"+
			"and that the component commands and the ui module are files inside DIR.\n"+
			"Prints the first problem, with the key in it.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	dir := fs.Arg(0)
	res := pluginCheckResult{Dir: dir, Regulus: *core}
	m, err := plugin.Check(dir, plugin.CheckOptions{CoreVersion: *core, RequireBuilt: *built})
	res.ID, res.Version = m.ID, m.Version
	if err == nil {
		res.OK = true
	} else {
		res.Error = err.Error()
		var ce *plugin.CheckError
		if errors.As(err, &ce) {
			res.Key = ce.Key
		}
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
	} else if res.OK {
		_, _ = fmt.Fprintf(stdout, "ok: %s (%s %s)\n", dir, res.ID, res.Version)
	} else {
		_, _ = fmt.Fprintf(stderr, "regulus: %s: %s\n", dir, res.Error)
	}
	if !res.OK {
		return 1
	}
	return 0
}
