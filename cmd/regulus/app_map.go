package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/CodexCircle/Regulus/internal/apps"
)

// appMapQuestion is a field that the reader cannot decide without asking a
// person (for example, a build-only service's image or a ${VAR:?message}).
type appMapQuestion struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Service string `json:"service,omitempty"`
	Key     string `json:"key"`
	Code    string `json:"code"`
}

// appMapResult is what `regulus app map <file>` prints as JSON (#1184).
type appMapResult struct {
	OK         bool             `json:"ok"`
	Path       string           `json:"path"`
	Components []apps.Component `json:"components"`
	Fields     []apps.Field     `json:"fields"`
	Notes      []apps.Note      `json:"notes"`
	Refusals   []apps.Note      `json:"refusals"`
	Questions  []appMapQuestion `json:"questions"`
	Template   string           `json:"template,omitempty"`
	Error      string           `json:"error,omitempty"`
}

// appMapCmd is `regulus app map`: it runs apps.Analyze — the exact same
// Compose reader the hub runs for automated apps (ARCH-6) — on one Compose
// file (or `-` for stdin). It reads nothing from the network, runs nothing,
// and prints components, fields, notes, refusals and questions as JSON.
func appMapCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("app map", flag.ContinueOnError)
	fs.SetOutput(stderr)
	envPath := fs.String("env", "", "optional .env.example file to merge variable defaults from")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, "Usage: regulus app map [flags] FILE|-\n\n"+
			"Reads a Compose file (or - for stdin) with the Compose reader of this\n"+
			"Regulus, without touching the network or running anything, and prints\n"+
			"components, fields, notes, refusals and questions as JSON.\n\nFlags:\n")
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
	var data []byte
	var err error
	if path == "-" {
		data, err = io.ReadAll(io.LimitReader(stdin, 2<<20))
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus: %v\n", err)
		return 1
	}
	var envData []byte
	if *envPath != "" {
		envData, err = os.ReadFile(*envPath)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "regulus: %v\n", err)
			return 1
		}
	}

	res := appMapResult{
		Path:       path,
		Components: []apps.Component{},
		Fields:     []apps.Field{},
		Notes:      []apps.Note{},
		Refusals:   []apps.Note{},
		Questions:  []appMapQuestion{},
	}

	analysis, err := apps.Analyze(apps.Input{
		Source:  apps.AnalysisSource{ComposePath: path, EnvPath: *envPath},
		Compose: string(data),
		Env:     string(envData),
	})
	if err != nil {
		res.OK = false
		res.Error = err.Error()
		writeAppMapJSON(stdout, res)
		return 1
	}

	res.OK = true
	res.Components = analysis.Components
	res.Fields = analysis.Fields
	res.Notes = analysis.Notes
	res.Template = analysis.Template
	for _, n := range analysis.Notes {
		if n.Level == apps.LevelError {
			res.Refusals = append(res.Refusals, n)
		}
	}
	for _, f := range analysis.Fields {
		if f.Required {
			code := "required_var"
			if f.Kind == apps.FieldImage {
				code = "required_image"
			}
			res.Questions = append(res.Questions, appMapQuestion{
				ID:      f.ID,
				Kind:    f.Kind,
				Service: f.Service,
				Key:     f.Key,
				Code:    code,
			})
		}
	}
	writeAppMapJSON(stdout, res)
	return 0
}

func writeAppMapJSON(w io.Writer, res appMapResult) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(res)
}
