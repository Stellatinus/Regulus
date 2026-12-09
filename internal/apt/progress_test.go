package apt

import (
	"context"
	"strings"
	"testing"
)

func TestExecRunnerStatusDescriptor(t *testing.T) {
	var lines []string
	out, err := ExecRunner{}.RunStatus(context.Background(), func(l string) { lines = append(lines, l) },
		"sh", "-c", "echo hello; echo 'pmstatus:a:100:Installed a (all)' >&3; echo bye")
	if err != nil {
		t.Skipf("no shell here: %v", err)
	}
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "pmstatus:a:") || !strings.Contains(string(out), "hello") || !strings.Contains(string(out), "bye") {
		t.Errorf("lines = %q, out = %q", lines, out)
	}
}
