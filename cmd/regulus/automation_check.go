package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/CodexCircle/Regulus/internal/automation"
)

type automationCheckResult struct {
	OK     bool                         `json:"ok"`
	Path   string                       `json:"path"`
	ID     string                       `json:"id,omitempty"`
	Name   string                       `json:"name,omitempty"`
	Errors []automation.ValidationError `json:"errors"`
}

func runAutomationCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 || args[0] != "check" {
		_, _ = fmt.Fprintln(stderr, "usage: regulus automation check [--json] <file|dir>")
		return 2
	}
	fs := flag.NewFlagSet("automation check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the result as JSON, with error codes, for tools")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: regulus automation check [--json] <file|dir>")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	path := fs.Arg(0)
	if info, serr := os.Stat(path); serr == nil && info.IsDir() {
		path = filepath.Join(path, "automation.yaml")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if *asJSON {
			writeAutomationJSON(stdout, automationCheckResult{
				OK:     false,
				Path:   path,
				Errors: []automation.ValidationError{{Code: "read_error", Field: "file", Message: err.Error()}},
			})
		} else {
			_, _ = fmt.Fprintf(stderr, "read %s: %v\n", path, err)
		}
		return 1
	}
	if automation.IsPackageManifest(data) {
		pkg, perr := automation.ParsePackage(data)
		if perr != nil {
			if *asJSON {
				writeAutomationJSON(stdout, automationCheckResult{
					OK:     false,
					Path:   path,
					Errors: []automation.ValidationError{{Code: "parse_error", Field: "package", Message: perr.Error()}},
				})
			} else {
				_, _ = fmt.Fprintf(stderr, "invalid automation package: %v\n", perr)
			}
			return 1
		}
		errs := automation.ValidatePackage(pkg, string(data))
		if errs == nil {
			errs = []automation.ValidationError{}
		}
		res := automationCheckResult{
			OK:     len(errs) == 0,
			Path:   path,
			ID:     pkg.ID,
			Name:   pkg.Title.EN,
			Errors: errs,
		}
		if *asJSON {
			writeAutomationJSON(stdout, res)
		} else if !res.OK {
			for _, e := range errs {
				_, _ = fmt.Fprintf(stderr, "%s: %s\n", path, e.Error())
			}
		} else {
			_, _ = fmt.Fprintf(stdout, "%s: ok (%s)\n", path, pkg.ID)
		}
		if !res.OK {
			return 1
		}
		return 0
	}
	def, err := automation.Parse(data)
	if err != nil {
		if *asJSON {
			writeAutomationJSON(stdout, automationCheckResult{
				OK:     false,
				Path:   path,
				Errors: []automation.ValidationError{{Code: "parse_error", Field: "definition", Message: err.Error()}},
			})
		} else {
			_, _ = fmt.Fprintf(stderr, "invalid automation: %v\n", err)
		}
		return 1
	}
	errs := automation.Validate(def)
	if errs == nil {
		errs = []automation.ValidationError{}
	}
	res := automationCheckResult{
		OK:     len(errs) == 0,
		Path:   path,
		ID:     def.ID,
		Name:   def.Name,
		Errors: errs,
	}
	if *asJSON {
		writeAutomationJSON(stdout, res)
	} else if !res.OK {
		for _, e := range errs {
			_, _ = fmt.Fprintf(stderr, "%s\n", e.Error())
		}
	} else {
		_, _ = fmt.Fprintf(stdout, "ok: %s (%s)\n", def.ID, def.Name)
	}
	if !res.OK {
		return 1
	}
	return 0
}

func writeAutomationJSON(w io.Writer, res automationCheckResult) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(res)
}
