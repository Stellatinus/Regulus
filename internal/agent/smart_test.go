package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CodexCircle/Regulus/internal/smart"
	"github.com/CodexCircle/Regulus/internal/update"
)

// smartRig is an agent with a fake systemd unit directory, a fake /sys/block
// and a fake helper that answers like `regulus smart-read` would.
type smartRig struct {
	a        *agent
	unitDir  string
	sysBlock string
}

func newSmartRig(t *testing.T, installUnit bool) *smartRig {
	t.Helper()
	r := &smartRig{unitDir: t.TempDir(), sysBlock: t.TempDir()}
	if installUnit {
		if err := os.WriteFile(filepath.Join(r.unitDir, "regulus-agent-smart.path"), []byte("[Path]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// One SATA disk as /sys shows it, with its serial.
	dev := filepath.Join(r.sysBlock, "sda")
	_ = os.MkdirAll(filepath.Join(dev, "device"), 0o755)
	_ = os.WriteFile(filepath.Join(dev, "size"), []byte("7814037168\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dev, "device", "model"), []byte("ST4000VN008-2DR166\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dev, "device", "vendor"), []byte("ATA\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dev, "device", "serial"), []byte("ZA1ABC23\n"), 0o644)
	r.a = &agent{opts: Options{Smart: SmartOptions{
		Unit: "regulus-agent-smart.path", Dir: filepath.Join(t.TempDir(), "smart-read"),
		UnitDirs: []string{r.unitDir}, SysBlock: r.sysBlock, UdevData: t.TempDir(),
		PickupTimeout: 300 * time.Millisecond, ResultTimeout: 2 * time.Second, Poll: 10 * time.Millisecond,
	}}}
	return r
}

type fixedRunner map[string]string

func (f fixedRunner) Run(_ context.Context, _, device string, _ int) ([]byte, bool, int, error) {
	return []byte(f[device]), false, 0, nil
}

// helper runs the root half in the background, as systemd would when the
// request appears.
func (r *smartRig) helper(t *testing.T, outputs map[string]string, smartctl string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h := smart.Helper{Dir: r.a.opts.Smart.Dir, SysBlock: r.sysBlock, Smartctl: smartctl, Run: fixedRunner(outputs)}
	go func() {
		for ctx.Err() == nil {
			if smart.RequestPending(h.Dir) {
				_, _ = h.Apply(ctx)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
}

func fakeSmartctl(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "smartctl")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "smart", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSmartWithoutTheHelperSaysSo(t *testing.T) {
	r := newSmartRig(t, false)
	rep := r.a.readSmart(context.Background())
	if rep.GetState() != smartNoHelper || len(rep.GetDisks()) != 0 || rep.GetSmartVersion() != smart.Version {
		t.Fatalf("report = %v", rep)
	}
}

func TestSmartWithTheHelperOffSaysNotGrantedAndLeavesNoRequest(t *testing.T) {
	r := newSmartRig(t, true) // the unit is there, nothing takes the request
	rep := r.a.readSmart(context.Background())
	if rep.GetState() != smartNotGranted || len(rep.GetDisks()) != 0 {
		t.Fatalf("report = %v", rep)
	}
	if smart.RequestPending(r.a.opts.Smart.Dir) {
		t.Fatal("a request the helper did not take must be withdrawn")
	}
}

func TestSmartWithoutSmartctlIsADistinctState(t *testing.T) {
	r := newSmartRig(t, true)
	dir := r.a.opts.Smart.Dir
	// A helper on a machine without smartmontools answers with its code.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			var req smart.Request
			if present, _ := update.TakeControl(filepath.Join(dir, "request.json"), &req); present {
				_ = update.WriteControl(filepath.Join(dir, "result.json"), smart.Result{ID: req.ID, Outcome: smart.OutcomeFailed, Code: smart.CodeNoSmartctl, Message: "smartctl is not installed"}, 0o644)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	rep := r.a.readSmart(context.Background())
	if rep.GetState() != smartSmartctlMissing || len(rep.GetDisks()) != 0 {
		t.Fatalf("report = %v", rep)
	}
}

func TestSmartReadsADiskWithItsIdentity(t *testing.T) {
	r := newSmartRig(t, true)
	r.helper(t, map[string]string{"sda": readFixture(t, "sata-hdd.json")}, fakeSmartctl(t))
	rep := r.a.readSmart(context.Background())
	if rep.GetState() != smartOK || len(rep.GetDisks()) != 1 || rep.GetReadAt() == nil {
		t.Fatalf("report = %v", rep)
	}
	d := rep.GetDisks()[0]
	if d.GetStatus() != smart.StatusOK || d.GetVerdict() != "passed" || d.GetDisk().GetSerial() != "ZA1ABC23" || d.GetDisk().GetModel() != "ST4000VN008-2DR166" {
		t.Fatalf("disk = %v", d)
	}
	found := false
	for _, v := range d.GetValues() {
		if v.GetMetric() == "reallocated_sectors" && v.GetSource() == "ata:5" && v.GetRaw() == 8 {
			found = true
		}
	}
	if !found {
		t.Fatalf("values = %v", d.GetValues())
	}
}

func TestSmartDropsTheValuesOfADiskThatChangedUnderItsName(t *testing.T) {
	r := newSmartRig(t, true)
	other := `{"device":{"protocol":"ATA"},"serial_number":"ANOTHER1","smart_status":{"passed":true},"power_on_time":{"hours":5}}`
	r.helper(t, map[string]string{"sda": other}, fakeSmartctl(t))
	rep := r.a.readSmart(context.Background())
	d := rep.GetDisks()[0]
	if d.GetStatus() != smart.StatusError || len(d.GetValues()) != 0 || d.GetVerdict() != "" {
		t.Fatalf("disk = %v", d)
	}
}

func TestSmartDisksMarksAnUnreadableDisk(t *testing.T) {
	disks := smartDisks([]smart.DeviceOutput{
		{Name: "sda", Error: "exec: no such file"},
		{Name: "sdb", Output: "{", Truncated: true},
		{Name: "../etc", Output: "{}"},
		{Name: "vda", Output: readFixture(t, "virtual.json")},
	}, nil)
	if len(disks) != 3 {
		t.Fatalf("disks = %v", disks)
	}
	if disks[0].GetStatus() != smart.StatusError || disks[1].GetStatus() != smart.StatusError || disks[2].GetStatus() != smart.StatusNoSmart {
		t.Fatalf("disks = %v", disks)
	}
	if disks[2].GetDisk().GetDevice() != "vda" || len(disks[2].GetValues()) != 0 {
		t.Fatalf("virtual = %v", disks[2])
	}
}
