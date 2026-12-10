package smart

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeRunner struct {
	outputs map[string]string
	ran     []string
	args    []string
}

func (f *fakeRunner) Run(_ context.Context, smartctl, device string, limit int) ([]byte, bool, int, error) {
	f.ran = append(f.ran, device)
	f.args = append(f.args, smartctl)
	out, ok := f.outputs[device]
	if !ok {
		return nil, false, -1, errors.New("no such device")
	}
	if len(out) > limit {
		return []byte(out[:limit]), true, 0, nil
	}
	return []byte(out), false, 0, nil
}

// sysBlock makes a fake /sys/block with the given devices and sizes.
func sysBlock(t *testing.T, devs map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, size := range devs {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name, "size"), []byte(size+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestDevicesKeepsOnlyNamesOfTheClosedPatternWithAMedium(t *testing.T) {
	dir := sysBlock(t, map[string]string{
		"sda": "100", "nvme0n1": "100", "vda": "100", "xvdb": "100",
		"loop0": "100", "dm-0": "100", "md0": "100", "sr0": "100", "zram0": "100",
		"sdb":       "0", // a card reader with no card
		"nvme0c0n1": "100", "sda1": "100",
	})
	got := strings.Join(Devices(dir), ",")
	if got != "nvme0n1,sda,vda,xvdb" {
		t.Fatalf("devices = %s", got)
	}
}

func TestValidDeviceRefusesAnythingThatIsNotADiskName(t *testing.T) {
	for _, bad := range []string{"", "../sda", "sda/../../etc", "sda;rm", "-a", "sda ", "nvme0", "nvme0n1p1", "SDA", "sdaaaaa"} {
		if ValidDevice(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, good := range []string{"sda", "sdab", "nvme0n1", "nvme12n3", "vda", "hdb", "xvda"} {
		if !ValidDevice(good) {
			t.Errorf("%q refused", good)
		}
	}
}

func helperFor(t *testing.T, run Runner, devs map[string]string) (Helper, string) {
	t.Helper()
	dir := t.TempDir()
	smartctl := filepath.Join(t.TempDir(), "smartctl")
	if err := os.WriteFile(smartctl, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return Helper{Dir: dir, SysBlock: sysBlock(t, devs), Smartctl: smartctl, Run: run, Now: func() time.Time { return time.Unix(1700000000, 0) }}, dir
}

func TestApplyReadsEveryDiskAndWritesTheResult(t *testing.T) {
	run := &fakeRunner{outputs: map[string]string{"sda": `{"a":1}`, "nvme0n1": `{"b":2}`}}
	h, dir := helperFor(t, run, map[string]string{"sda": "10", "nvme0n1": "10", "loop0": "10"})
	if err := WriteRequest(dir, Request{ID: "r1", Op: OpRead}); err != nil {
		t.Fatal(err)
	}
	res, err := h.Apply(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != OutcomeDone || res.ID != "r1" || len(res.Devices) != 2 {
		t.Fatalf("result = %+v", res)
	}
	if strings.Join(run.ran, ",") != "nvme0n1,sda" {
		t.Fatalf("ran %v", run.ran)
	}
	if RequestPending(dir) {
		t.Fatal("the request must be taken")
	}
	read, ok := ReadResult(dir)
	if !ok || read.ID != "r1" || read.Devices[1].Output != `{"a":1}` {
		t.Fatalf("read back %+v %v", read, ok)
	}
}

func TestApplyTakesNoDeviceFromTheRequest(t *testing.T) {
	run := &fakeRunner{outputs: map[string]string{"sda": `{}`}}
	h, dir := helperFor(t, run, map[string]string{"sda": "10"})
	// A request is only an id and an operation: extra fields an agent (or
	// someone with its user) puts in it are not read.
	if err := os.WriteFile(filepath.Join(dir, requestName), []byte(`{"id":"x","op":"smart.read","device":"/etc/shadow","args":["-t","long"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(run.ran, ",") != "sda" {
		t.Fatalf("ran %v", run.ran)
	}
}

func TestApplyRefusesAnotherOperationAndABrokenRequest(t *testing.T) {
	run := &fakeRunner{}
	h, dir := helperFor(t, run, map[string]string{"sda": "10"})
	_ = WriteRequest(dir, Request{ID: "r2", Op: "smart.selftest"})
	res, err := h.Apply(context.Background())
	if err == nil || res.Code != CodeUnknownOp || len(run.ran) != 0 {
		t.Fatalf("res = %+v err = %v ran %v", res, err, run.ran)
	}
	if err := os.WriteFile(filepath.Join(dir, requestName), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err = h.Apply(context.Background())
	if err == nil || res.Code != CodeInvalidRequest || RequestPending(dir) {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if _, err := h.Apply(context.Background()); !errors.Is(err, ErrNoRequest) {
		t.Fatalf("err = %v", err)
	}
}

func TestApplySaysWhenSmartctlIsMissing(t *testing.T) {
	h, dir := helperFor(t, &fakeRunner{}, map[string]string{"sda": "10"})
	h.Smartctl = ""
	old := smartctlPaths
	smartctlPaths = []string{filepath.Join(t.TempDir(), "none")}
	t.Cleanup(func() { smartctlPaths = old })
	_ = WriteRequest(dir, Request{ID: "r3", Op: OpRead})
	res, err := h.Apply(context.Background())
	if err == nil || res.Code != CodeNoSmartctl {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if r, ok := ReadResult(dir); !ok || r.Code != CodeNoSmartctl {
		t.Fatalf("result file %+v", r)
	}
}

func TestApplyBoundsTheOutputOfADisk(t *testing.T) {
	run := &fakeRunner{outputs: map[string]string{"sda": strings.Repeat("x", MaxOutput+100), "sdb": "{}"}}
	h, dir := helperFor(t, run, map[string]string{"sda": "10", "sdb": "10"})
	_ = WriteRequest(dir, Request{ID: "r4", Op: OpRead})
	res, err := h.Apply(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Devices[0].Output) != MaxOutput || !res.Devices[0].Truncated || res.Devices[1].Output != "{}" {
		t.Fatalf("devices: %d %v %q", len(res.Devices[0].Output), res.Devices[0].Truncated, res.Devices[1].Output)
	}
}

func TestReadResultRefusesALink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	_ = os.WriteFile(target, []byte(`{"id":"x","outcome":"done"}`), 0o644)
	if err := os.Symlink(target, filepath.Join(dir, resultName)); err != nil {
		t.Fatal(err)
	}
	if _, ok := ReadResult(dir); ok {
		t.Fatal("a link must not be followed")
	}
}

func TestLimitedBuffer(t *testing.T) {
	var b limitedBuffer
	b.limit = 5
	_, _ = b.Write([]byte("abc"))
	_, _ = b.Write([]byte("defg"))
	_, _ = b.Write([]byte("h"))
	if b.buf.String() != "abcde" || !b.over {
		t.Fatalf("%q %v", b.buf.String(), b.over)
	}
}
