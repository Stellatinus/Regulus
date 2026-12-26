package apt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type configDump struct {
	out []byte
	err error
}

func (c configDump) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	if name != "apt-config" || len(args) != 2 || args[0] != "dump" || args[1] != "APT::Periodic" {
		return nil, errors.New("unexpected command")
	}
	return c.out, c.err
}

func TestUnattendedUpgrades(t *testing.T) {
	const (
		program = "usr/bin/unattended-upgrade"
		wants   = "etc/systemd/system/timers.target.wants/apt-daily-upgrade.timer"
		unit    = "etc/systemd/system/apt-daily-upgrade.timer"
	)
	yes, no := true, false
	for _, tc := range []struct {
		name    string
		fixture string // output of apt-config; empty: it fails
		files   []string
		mask    bool
		noApt   bool
		want    *bool
	}{
		{name: "on", fixture: "periodic-on.txt", files: []string{program, wants}, want: &yes},
		{name: "switched off", fixture: "periodic-off.txt", files: []string{program, wants}, want: &no},
		{name: "periodic disabled", fixture: "periodic-disabled.txt", files: []string{program, wants}, want: &no},
		{name: "not configured", fixture: "periodic-unset.txt", files: []string{program, wants}, want: &no},
		{name: "not installed", fixture: "periodic-on.txt", files: []string{wants}, want: &no},
		{name: "timer disabled", fixture: "periodic-on.txt", files: []string{program}, want: &no},
		{name: "timer masked", fixture: "periodic-on.txt", files: []string{program, wants}, mask: true, want: &no},
		{name: "apt-config fails", files: []string{program, wants}},
		{name: "no apt", fixture: "periodic-on.txt", files: []string{program, wants}, noApt: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, f := range tc.files {
				p := filepath.Join(root, f)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if tc.mask {
				if err := os.Symlink(os.DevNull, filepath.Join(root, unit)); err != nil {
					t.Fatal(err)
				}
			}
			run := configDump{err: errors.New("broken")}
			if tc.fixture != "" {
				out, err := os.ReadFile(filepath.Join("testdata", tc.fixture))
				if err != nil {
					t.Fatal(err)
				}
				run = configDump{out: out}
			}
			o := Observer{Root: root, Run: run, LookPath: func(string) (string, error) {
				if tc.noApt {
					return "", errors.New("not found")
				}
				return "/usr/bin/apt", nil
			}}
			got := o.UnattendedUpgrades(context.Background())
			switch {
			case tc.want == nil && got != nil:
				t.Fatalf("got %v, want not known", *got)
			case tc.want != nil && (got == nil || *got != *tc.want):
				t.Fatalf("got %v, want %v", got, *tc.want)
			}
		})
	}
}
