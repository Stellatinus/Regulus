package main

import (
	"bytes"
	"context"
	"testing"
)

// Promotion is not available: no command prints a token or claims a change.
func TestPromoteCommandsFailClosed(t *testing.T) {
	for _, args := range [][]string{{"request"}, {"approve"}, {"demote"}} {
		var stdout, stderr bytes.Buffer
		if code := promoteMain(context.Background(), args, &stdout, &stderr); code == 0 {
			t.Errorf("%v: exit 0", args)
		}
		if stdout.Len() != 0 || stderr.Len() == 0 {
			t.Errorf("%v: stdout %q, stderr %q", args, stdout.String(), stderr.String())
		}
	}
}
