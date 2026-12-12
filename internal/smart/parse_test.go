package smart

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func valueOf(d Disk, metric string) (Value, bool) {
	for _, v := range d.Values {
		if v.Metric == metric {
			return v, true
		}
	}
	return Value{}, false
}

func wantValue(t *testing.T, d Disk, metric, source string, raw int64) {
	t.Helper()
	v, ok := valueOf(d, metric)
	if !ok {
		t.Fatalf("no %s in %+v", metric, d.Values)
	}
	if v.Source != source || v.Raw != raw {
		t.Fatalf("%s = %+v, want source %s raw %d", metric, v, source, raw)
	}
}

func TestParseASATADiskKeepsTheValuesWithTheirAttributeIDs(t *testing.T) {
	d := Parse(fixture(t, "sata-hdd.json"))
	if d.Status != StatusOK || d.Protocol != "ATA" || d.Verdict != "passed" || d.LogicalBlockSize != 512 || d.Serial != "ZA1ABC23" {
		t.Fatalf("disk = %+v", d)
	}
	wantValue(t, d, "power_on_hours", "smartctl:power_on_time.hours", 33612)
	wantValue(t, d, "power_cycles", "smartctl:power_cycle_count", 41)
	wantValue(t, d, "temperature_celsius", "smartctl:temperature.current", 34)
	wantValue(t, d, "reallocated_sectors", "ata:5", 8)
	wantValue(t, d, "pending_sectors", "ata:197", 2)
	wantValue(t, d, "offline_uncorrectable", "ata:198", 0)
	wantValue(t, d, "reported_uncorrectable", "ata:187", 0)
	wantValue(t, d, "crc_errors", "ata:199", 0)
	wantValue(t, d, "lbas_written", "ata:241", 61987364213)
	if v, _ := valueOf(d, "reallocated_sectors"); v.Normalized != 100 {
		t.Fatalf("normalized = %d", v.Normalized)
	}
	// The packed raw value of attribute 194 is not read as a temperature:
	// smartctl's own reading of it is.
	for _, v := range d.Values {
		if v.Source == "ata:194" || v.Source == "ata:1" {
			t.Fatalf("an attribute that is not kept was reported: %+v", v)
		}
	}
	if _, ok := valueOf(d, "wear_leveling"); ok {
		t.Fatal("a disk without a wear attribute got one")
	}
}

func TestParseASATASSDReportsWearAndAFailedVerdict(t *testing.T) {
	d := Parse(fixture(t, "sata-ssd.json"))
	if d.Status != StatusOK || d.Verdict != "failed" {
		t.Fatalf("disk = %+v", d)
	}
	v, ok := valueOf(d, "wear_leveling")
	if !ok || v.Source != "ata:177" || v.Normalized != 91 || v.Raw != 88 {
		t.Fatalf("wear = %+v", v)
	}
	wantValue(t, d, "percentage_used", "ata:devstat.percentage_used", 9)
	if _, ok := valueOf(d, "pending_sectors"); ok {
		t.Fatal("an attribute the drive does not report must not be invented")
	}
}

func TestParseAnNVMeDisk(t *testing.T) {
	d := Parse(fixture(t, "nvme.json"))
	if d.Status != StatusOK || d.Protocol != "NVMe" || d.Verdict != "passed" {
		t.Fatalf("disk = %+v", d)
	}
	wantValue(t, d, "percentage_used", "nvme:percentage_used", 3)
	wantValue(t, d, "available_spare", "nvme:available_spare", 100)
	wantValue(t, d, "available_spare_threshold", "nvme:available_spare_threshold", 10)
	wantValue(t, d, "data_units_written", "nvme:data_units_written", 38114220)
	wantValue(t, d, "media_errors", "nvme:media_errors", 0)
	wantValue(t, d, "unsafe_shutdowns", "nvme:unsafe_shutdowns", 57)
	wantValue(t, d, "power_on_hours", "smartctl:power_on_time.hours", 9012)
	wantValue(t, d, "temperature_celsius", "smartctl:temperature.current", 41)
}

func TestParseASASDisk(t *testing.T) {
	d := Parse(fixture(t, "sas.json"))
	if d.Status != StatusOK || d.Protocol != "SCSI" || d.Verdict != "passed" {
		t.Fatalf("disk = %+v", d)
	}
	wantValue(t, d, "reallocated_sectors", "scsi:grown_defect_list", 12)
	wantValue(t, d, "power_cycles", "scsi:start_stop_cycle_counter.accumulated_start_stop_cycles", 86)
	wantValue(t, d, "uncorrected_write_errors", "scsi:error_counter_log.write.total_uncorrected_errors", 1)
	wantValue(t, d, "uncorrected_read_errors", "scsi:error_counter_log.read.total_uncorrected_errors", 0)
	// A number written as a string is read, and the fraction dropped.
	wantValue(t, d, "gigabytes_written", "scsi:error_counter_log.write.gigabytes_processed", 98234)
	wantValue(t, d, "power_on_hours", "smartctl:power_on_time.hours", 51234)
}

func TestParseAUSBBridgeWithoutSmartSaysSoAndInventsNothing(t *testing.T) {
	d := Parse(fixture(t, "usb-bridge.json"))
	if d.Status != StatusNoSmart || len(d.Values) != 0 || d.Verdict != "" {
		t.Fatalf("disk = %+v", d)
	}
	if !strings.Contains(d.Message, "Unknown USB bridge") {
		t.Fatalf("message = %q", d.Message)
	}
}

func TestParseAVirtualDiskSaysNoSmartEvenWithAZeroTemperature(t *testing.T) {
	d := Parse(fixture(t, "virtual.json"))
	if d.Status != StatusNoSmart || len(d.Values) != 0 {
		t.Fatalf("disk = %+v", d)
	}
	if !strings.Contains(d.Message, "Unavailable") {
		t.Fatalf("message = %q", d.Message)
	}
}

func TestParseASleepingDisk(t *testing.T) {
	d := Parse(fixture(t, "standby.json"))
	if d.Status != StatusStandby || len(d.Values) != 0 {
		t.Fatalf("disk = %+v", d)
	}
}

func TestParseRefusesWhatIsNotUsable(t *testing.T) {
	for name, out := range map[string]string{
		"empty":         "",
		"spaces":        "  \n",
		"not json":      "smartctl 7.4: command not found",
		"cut in half":   `{"smartctl": {"exit_status": 0}, "smart_status": {"pas`,
		"wrong type":    `{"ata_smart_attributes": {"table": "everything"}}`,
		"array at root": `[1, 2, 3]`,
	} {
		t.Run(name, func(t *testing.T) {
			d := Parse([]byte(out))
			if d.Status != StatusError || len(d.Values) != 0 || d.Message == "" {
				t.Fatalf("disk = %+v", d)
			}
		})
	}
}

func TestParseRefusesAnOversizedOutput(t *testing.T) {
	big := `{"smartctl": {"messages": [{"string": "` + strings.Repeat("A", MaxOutput) + `"}]}}`
	d := Parse([]byte(big))
	if d.Status != StatusError || !strings.Contains(d.Message, "larger") {
		t.Fatalf("disk = %+v", d)
	}
}

func TestParseHostileOutput(t *testing.T) {
	// What a drive's firmware or a broken bridge could put in the output:
	// control characters, escape sequences and a very long text in the
	// fields that are shown, numbers far out of range, numbers as strings
	// that are not numbers, and a huge attribute table.
	var rows []string
	for i := 0; i < 2000; i++ {
		rows = append(rows, `{"id": 1, "value": 100, "raw": {"value": 1}}`)
	}
	out := `{
	  "smartctl": {"messages": [{"string": "\u001b[31mred\u0007\u0000 ` + strings.Repeat("x", 1000) + `"}]},
	  "device": {"protocol": "ATA\u001b[2J` + strings.Repeat("P", 100) + `"},
	  "serial_number": "SER\nIAL` + "\u202e" + `",
	  "logical_block_size": 99999999999,
	  "smart_status": {"passed": true},
	  "power_on_time": {"hours": 1e300},
	  "power_cycle_count": -1e300,
	  "temperature": {"current": "hot"},
	  "ata_smart_attributes": {"table": [` + strings.Join(rows, ",") + `, {"id": 5, "value": 9999, "raw": {"value": 184467440737095516150}}]}
	}`
	d := Parse([]byte(out))
	if d.Status != StatusOK {
		t.Fatalf("status = %s (%s)", d.Status, d.Message)
	}
	for _, r := range d.Protocol + d.Serial {
		if r < 0x20 || r == 0x7f || r == 0x202e {
			t.Fatalf("a control character survived: %q %q", d.Protocol, d.Serial)
		}
	}
	if len([]rune(d.Protocol)) > 16 {
		t.Fatalf("protocol not cut: %d", len(d.Protocol))
	}
	if d.LogicalBlockSize != 0 {
		t.Fatalf("an absurd block size was kept: %d", d.LogicalBlockSize)
	}
	if v, _ := valueOf(d, "power_on_hours"); v.Raw != math.MaxInt64 {
		t.Fatalf("an out of range number is clamped, got %d", v.Raw)
	}
	if v, _ := valueOf(d, "power_cycles"); v.Raw != math.MinInt64 {
		t.Fatalf("an out of range number is clamped, got %d", v.Raw)
	}
	if _, ok := valueOf(d, "temperature_celsius"); ok {
		t.Fatal("a temperature that is not a number must be absent")
	}
	// Attribute 5 sits after the part of the table that is read.
	if _, ok := valueOf(d, "reallocated_sectors"); ok {
		t.Fatal("the table must be read only up to its limit")
	}
}

func TestCleanKeepsPrintableTextOnly(t *testing.T) {
	if got := clean("a\x00b\x1b[0mcè", 10); got != "ab[0mcè" {
		t.Fatalf("clean = %q", got)
	}
	if got := clean(strings.Repeat("é", 50), 5); got != "ééééé" {
		t.Fatalf("clean = %q", got)
	}
}

func TestSameSerial(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"ZA1ABC23", "za1abc23", true},
		{"", "X", true},
		{"  ZA1ABC23 ", "ZA1ABC23", true},
		{"WD-WCC4E1234567", "WCC4E1234567", true},
		{"ZA1ABC23", "ZA9XYZ99", false},
	} {
		if got := SameSerial(c.a, c.b); got != c.want {
			t.Errorf("SameSerial(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
