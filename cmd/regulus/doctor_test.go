package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/CodexCircle/Regulus/internal/doctor"
)

func TestRunDoctorJSON(t *testing.T) {
	var out, errOut bytes.Buffer
	code := runDoctorTo([]string{"--json"}, &out, &errOut)
	if code != 0 && code != 1 {
		t.Fatalf("unexpected exit code %d: %s", code, errOut.String())
	}
	var rep doctor.Report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("invalid json output: %v\n%s", err, out.String())
	}
	if len(rep.Checks) == 0 {
		t.Fatalf("expected non-empty checks in report")
	}
}
