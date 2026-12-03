package power

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeRun struct {
	calls [][]string
	err   error
}

func (f *fakeRun) Run(_ context.Context, name string, args ...string) error {
	f.calls = append(f.calls, append([]string{name}, args...))
	return f.err
}

func request(t *testing.T, dir string, req Request) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := WriteRequest(dir, req); err != nil {
		t.Fatal(err)
	}
}

func TestEachOperationRunsOneFixedCommand(t *testing.T) {
	for op, want := range map[string]string{OpReboot: "systemctl reboot", OpPoweroff: "systemctl poweroff"} {
		dir := t.TempDir()
		request(t, dir, Request{ID: "r1", Op: op, RequestedBy: "hub", RequestedAt: time.Now()})
		run := &fakeRun{}
		res, err := Helper{Dir: dir, Run: run}.Apply(context.Background())
		if err != nil || res.Outcome != OutcomeAccepted {
			t.Fatalf("%s: %v %v", op, res, err)
		}
		if len(run.calls) != 1 || strings.Join(run.calls[0], " ") != want {
			t.Errorf("%s ran %v, want %q", op, run.calls, want)
		}
		if got, ok := ReadResult(dir); !ok || got.ID != "r1" || got.Outcome != OutcomeAccepted {
			t.Errorf("result = %v %v", got, ok)
		}
		if RequestPending(dir) {
			t.Errorf("%s: the request stayed, so the path unit would start the helper again", op)
		}
	}
}

// Nothing from the request reaches a command line: a name that is not one of
// the two is refused, whatever it holds, and nothing runs.
func TestNothingFromTheRequestReachesACommand(t *testing.T) {
	for _, op := range []string{"", "system.reboot; rm -rf /", "apt.upgrade", "reboot", "../../x", "system.poweroff --force"} {
		dir := t.TempDir()
		request(t, dir, Request{ID: "r2", Op: op})
		run := &fakeRun{}
		res, err := Helper{Dir: dir, Run: run}.Apply(context.Background())
		if err == nil || res.Outcome != OutcomeFailed || res.Code != CodeUnknownOp {
			t.Errorf("%q: %v %v", op, res, err)
		}
		if len(run.calls) != 0 {
			t.Errorf("%q ran %v", op, run.calls)
		}
		if res.Op != "" || strings.Contains(res.Message, "rm -rf") {
			t.Errorf("%q was echoed: %+v", op, res)
		}
	}
}

func TestAnUnreadableRequestIsRemovedAndRefused(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "request.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := &fakeRun{}
	res, err := Helper{Dir: dir, Run: run}.Apply(context.Background())
	if err == nil || res.Code != CodeInvalidRequest || len(run.calls) != 0 || RequestPending(dir) {
		t.Errorf("%v %v %v", res, err, run.calls)
	}
}

func TestNoRequestMeansNothingToDo(t *testing.T) {
	if _, err := (Helper{Dir: t.TempDir()}).Apply(context.Background()); !errors.Is(err, ErrNoRequest) {
		t.Errorf("err = %v", err)
	}
}

func TestACommandThatFailsIsReported(t *testing.T) {
	dir := t.TempDir()
	request(t, dir, Request{ID: "r3", Op: OpReboot})
	res, err := Helper{Dir: dir, Run: &fakeRun{err: errors.New("boom")}}.Apply(context.Background())
	if err == nil || res.Outcome != OutcomeFailed || res.Code != CodeFailed {
		t.Errorf("%v %v", res, err)
	}
	if got, _ := ReadResult(dir); got.Outcome != OutcomeFailed {
		t.Errorf("the result file says %v", got)
	}
}
