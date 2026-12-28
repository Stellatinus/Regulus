package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/CodexCircle/Regulus/internal/doctor"
)

func runDoctor(args []string) int {
	return runDoctorTo(args, os.Stdout, os.Stderr)
}

func runDoctorTo(args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(errOut)
	jsonOut := fs.Bool("json", false, "output machine-readable JSON")
	cfgPath := fs.String("config", "", "path to hub config.yaml")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rep := doctor.Run(ctx, doctor.Options{ConfigPath: *cfgPath})
	if *jsonOut {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		_, _ = fmt.Fprintf(out, "Regulus Doctor (role: %s, overall: %s)\n", rep.Role, strings.ToUpper(rep.Status))
		for _, c := range rep.Checks {
			_, _ = fmt.Fprintf(out, "  [%-4s] %-18s %s\n", strings.ToUpper(c.Status), c.ID, c.Summary)
			if c.Detail != "" {
				_, _ = fmt.Fprintf(out, "         detail: %s\n", c.Detail)
			}
			if c.Remediation != "" {
				_, _ = fmt.Fprintf(out, "         fix:    %s\n", c.Remediation)
			}
		}
	}
	if rep.Status == doctor.StatusFail {
		return 1
	}
	return 0
}
