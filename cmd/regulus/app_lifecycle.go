package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/CodexCircle/Regulus/internal/apps"
)

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

func appPruneImagesCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("app prune-images", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dryRun := fs.Bool("dry-run", false, "list removable images without deleting them")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	res, err := apps.PruneUnusedImages(context.Background(), apps.ExecRunner{}, map[string]bool{}, *dryRun)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus app prune-images: %v\n", err)
		return 1
	}
	if *asJSON {
		_ = json.NewEncoder(stdout).Encode(res)
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "Removed %d unused image(s) (dry-run=%v)\n", len(res.Removed), res.DryRun)
	return 0
}

func appBackupCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("app backup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	appID := fs.String("app", "", "app id")
	consistency := fs.String("consistency", "stop", "consistency mode: stop, dump, snapshot")
	outPath := fs.String("out", "", "output archive path")
	passphrase := fs.String("passphrase", "", "optional passphrase to encrypt the backup")
	var vols multiFlag
	fs.Var(&vols, "volume", "volume mapping name=dir (repeatable)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *appID == "" || *outPath == "" || len(vols) == 0 {
		_, _ = fmt.Fprintln(stderr, "Usage: regulus app backup --app ID --volume name=dir --out FILE [--consistency stop|dump|snapshot] [--passphrase PASS]")
		return 2
	}
	volMap := map[string]string{}
	for _, v := range vols {
		k, p, ok := strings.Cut(v, "=")
		if !ok || k == "" || p == "" {
			_, _ = fmt.Fprintf(stderr, "invalid --volume %q, want name=dir\n", v)
			return 2
		}
		volMap[k] = p
	}
	manifest, data, err := apps.BackupVolumes(context.Background(), apps.VolumeBackupOptions{
		AppID:       *appID,
		Consistency: *consistency,
		Volumes:     volMap,
		Passphrase:  *passphrase,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus app backup: %v\n", err)
		return 1
	}
	if err := os.WriteFile(*outPath, data, 0o600); err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus app backup: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Backed up %d file(s) for %s to %s (encrypted=%v)\n", len(manifest.Files), *appID, *outPath, manifest.Encrypted)
	return 0
}

func appRestoreCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("app restore", flag.ContinueOnError)
	fs.SetOutput(stderr)
	appID := fs.String("app", "", "app id")
	inPath := fs.String("in", "", "input archive path")
	passphrase := fs.String("passphrase", "", "passphrase if archive is encrypted")
	var vols multiFlag
	fs.Var(&vols, "volume", "target volume mapping name=dir (repeatable)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *appID == "" || *inPath == "" || len(vols) == 0 {
		_, _ = fmt.Fprintln(stderr, "Usage: regulus app restore --app ID --volume name=dir --in FILE [--passphrase PASS]")
		return 2
	}
	volMap := map[string]string{}
	for _, v := range vols {
		k, p, ok := strings.Cut(v, "=")
		if !ok || k == "" || p == "" {
			_, _ = fmt.Fprintf(stderr, "invalid --volume %q, want name=dir\n", v)
			return 2
		}
		volMap[k] = p
	}
	raw, err := os.ReadFile(*inPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus app restore: %v\n", err)
		return 1
	}
	manifest, err := apps.RestoreVolumes(context.Background(), apps.VolumeRestoreOptions{
		AppID:         *appID,
		TargetVolumes: volMap,
		Passphrase:    *passphrase,
	}, raw)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus app restore: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Restored %d file(s) for %s\n", len(manifest.Files), *appID)
	return 0
}

func appImportComposeCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("app import-compose", flag.ContinueOnError)
	fs.SetOutput(stderr)
	envPath := fs.String("env", "", "optional .env file")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintln(stderr, "Usage: regulus app import-compose [--env FILE] [--json] FILE|-")
		return 2
	}
	var data []byte
	var err error
	if fs.Arg(0) == "-" {
		data, err = io.ReadAll(io.LimitReader(stdin, 2<<20))
	} else {
		data, err = os.ReadFile(fs.Arg(0))
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus app import-compose: %v\n", err)
		return 1
	}
	var envData []byte
	if *envPath != "" {
		envData, err = os.ReadFile(*envPath)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "regulus app import-compose: %v\n", err)
			return 1
		}
	}
	plan, err := apps.ImportComposeStack(string(data), string(envData))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "regulus app import-compose: %v\n", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(plan)
	} else {
		_, _ = fmt.Fprintf(stdout, "Compose import OK=%v (violations=%d)\n", plan.OK, len(plan.Violations))
		for _, v := range plan.Violations {
			_, _ = fmt.Fprintf(stdout, "  [%s] %s: %s\n    suggestion: %s\n", v.Service, v.Code, v.Message, v.Suggestion)
		}
	}
	if !plan.OK {
		return 1
	}
	return 0
}
