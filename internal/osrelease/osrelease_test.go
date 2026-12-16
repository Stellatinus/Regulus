package osrelease

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type fake struct {
	out  string
	err  error
	env  []string
	name string
	args []string
}

func (f *fake) Run(_ context.Context, env []string, name string, args ...string) ([]byte, error) {
	f.env, f.name, f.args = env, name, args
	return []byte(f.out), f.err
}

func osFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "os-release")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheckOutcomes(t *testing.T) {
	file := osFile(t, "NAME=\"Ubuntu\"\nVERSION_ID=\"22.04\"\n")
	for _, tc := range []struct {
		name, out, outcome, version, reason string
		err                                 error
	}{
		{"none", "Checking for a new Ubuntu release\nNo new release found.\n", None, "", "", nil},
		{"none with exit 1", "No new release found.\n", None, "", "", errors.New("exit status 1")},
		{"available", "Checking for a new Ubuntu release\nNew release '24.04.1 LTS' available.\nRun 'do-release-upgrade' to upgrade to it.\n", Available, "24.04.1 LTS", "", nil},
		{"unexpected", "Checking for a new Ubuntu release\nPlease install all available updates for your release before upgrading.\n", Failed, "", "Please install all available updates for your release before upgrading.", nil},
		{"no network", "", Failed, "", "exit status 1", errors.New("exit status 1")},
		{"silent", "", Failed, "", "the check printed nothing", nil},
		{"empty version", "New release '' available.\n", Failed, "", "New release '' available.", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{out: tc.out, err: tc.err}
			res, err := Check(context.Background(), f, "/data", file)
			if err != nil {
				t.Fatal(err)
			}
			if res.Outcome != tc.outcome || res.Version != tc.version || res.Reason != tc.reason || res.Current != "22.04" {
				t.Fatalf("got %+v", res)
			}
			// Fixed command, fixed arguments, a fixed environment with its own home.
			if f.name != "do-release-upgrade" || strings.Join(f.args, " ") != "-c" {
				t.Fatalf("ran %s %v", f.name, f.args)
			}
			if !strings.Contains(strings.Join(f.env, " "), "HOME=/data") || !strings.Contains(strings.Join(f.env, " "), "LC_ALL=C") {
				t.Fatalf("env %v", f.env)
			}
		})
	}
}

func TestCheckWithoutTool(t *testing.T) {
	f := &fake{err: exec.ErrNotFound}
	if _, err := Check(context.Background(), f, "/data", ""); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
}

func TestCheckTimeout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := Check(ctx, &fake{err: context.Canceled}, "/data", "")
	if err != nil || res.Outcome != Failed || res.Reason == "" {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestReasonIsBoundedAndPlain(t *testing.T) {
	long := strings.Repeat("x", 1000) + "\x1b[31m"
	res := Parse(Result{}, []byte(long+"\n"), nil)
	if len(res.Reason) != maxReason || strings.ContainsRune(res.Reason, 0x1b) {
		t.Fatalf("reason %q", res.Reason)
	}
}

func TestCappedOutput(t *testing.T) {
	c := &capped{}
	n, _ := c.Write([]byte(strings.Repeat("a", MaxOutput+100)))
	if n != MaxOutput+100 || c.buf.Len() != MaxOutput {
		t.Fatalf("n=%d len=%d", n, c.buf.Len())
	}
}
