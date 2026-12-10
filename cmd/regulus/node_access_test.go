package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// emptyHost is a machine in a temporary directory: no sshd, no account, no
// files, and a user that is not root.
type emptyHost struct{ root string }

func (h emptyHost) Path(abs string) string { return filepath.Join(h.root, abs) }
func (h emptyHost) Run(context.Context, string, ...string) ([]byte, error) {
	return nil, errors.New("not available in this test")
}
func (h emptyHost) LookPath(string) (string, error) { return "", errors.New("not found") }
func (h emptyHost) Euid() int                       { return 1000 }
func (h emptyHost) Chown(string, string) error      { return errors.New("not available in this test") }
func (h emptyHost) SelfTest(context.Context, string, []byte, string) error {
	return errors.New("not available in this test")
}

func runNA(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := nodeAccessCommand(context.Background(), args, emptyHost{t.TempDir()}, &out, &errb)
	return code, out.String(), errb.String()
}

func TestNodeAccessStatusWorksWithoutRoot(t *testing.T) {
	code, out, _ := runNA(t, "status")
	if code != 0 || !strings.Contains(out, "SSH access: off") {
		t.Fatalf("code %d, output %q", code, out)
	}
	code, out, _ = runNA(t, "status", "--json")
	if code != 0 || !strings.Contains(out, `"enabled": false`) || !strings.Contains(out, `"username": "regulus-ssh"`) {
		t.Fatalf("code %d, output %q", code, out)
	}
}

func TestNodeAccessEnableAndDisableNeedRoot(t *testing.T) {
	for _, sub := range []string{"enable", "disable"} {
		code, _, errOut := runNA(t, sub)
		if code != 1 || !strings.Contains(errOut, "needs root: run it with sudo") {
			t.Errorf("%s: code %d, stderr %q", sub, code, errOut)
		}
	}
}

func TestNodeAccessUsageErrors(t *testing.T) {
	if code, _, errOut := runNA(t); code != 2 || !strings.Contains(errOut, "Usage: regulus node-access") {
		t.Errorf("no argument: %d %q", code, errOut)
	}
	if code, _, errOut := runNA(t, "frobnicate"); code != 2 || !strings.Contains(errOut, "unknown node-access command") {
		t.Errorf("unknown: %d %q", code, errOut)
	}
	if code, _, _ := runNA(t, "status", "--purge"); code != 2 {
		t.Errorf("a flag of another command: %d", code)
	}
	if code, _, _ := runNA(t, "status", "extra"); code != 2 {
		t.Errorf("a stray argument: %d", code)
	}
	if code, _, _ := runNA(t, "help"); code != 0 {
		t.Errorf("help: %d", code)
	}
}
