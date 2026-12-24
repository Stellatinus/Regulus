package main

import (
	"fmt"
	"io"
	"os"

	"github.com/CodexCircle/Regulus/internal/automation"
)

func runAutomationCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) < 2 || args[0] != "check" {
		_, _ = fmt.Fprintln(stderr, "usage: regulus automation check <file>")
		return 2
	}
	data, err := os.ReadFile(args[1])
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "read %s: %v\n", args[1], err)
		return 1
	}
	def, err := automation.Parse(data)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "invalid automation: %v\n", err)
		return 1
	}
	if errs := automation.Validate(def); len(errs) > 0 {
		for _, e := range errs {
			_, _ = fmt.Fprintf(stderr, "%s\n", e.Error())
		}
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "ok: %s (%s)\n", def.ID, def.Name)
	return 0
}
