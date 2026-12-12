package smart

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// Version is the version of the report the agent sends (SmartReport.smart_version).
const Version = 1

// MaxOutput is the most of smartctl's output for one disk that is kept and
// parsed. A healthy disk prints 5 to 60 KiB; more is cut by the helper and
// refused here.
const MaxOutput = 512 << 10

// Status of one disk.
const (
	StatusOK      = "ok"
	StatusNoSmart = "no_smart"
	StatusStandby = "standby"
	StatusError   = "error"
)

// Value is one value as the drive reports it.
type Value struct {
	Metric     string
	Source     string
	Raw        int64
	Normalized uint32
}

// Disk is what Parse made of the output of smartctl for one disk.
type Disk struct {
	Status   string
	Protocol string
	// Verdict is "passed", "failed" or "".
	Verdict          string
	Values           []Value
	Message          string
	LogicalBlockSize uint32
	// Serial is the serial number smartctl read, to check that the device is
	// still the disk the agent read from /sys.
	Serial string
}

// num is a number of smartctl's output: a JSON number, or a string holding
// one (SCSI's gigabytes_processed). Whatever does not fit in an int64 is
// clamped; a fraction is dropped. A value that is not a number is absent.
type num struct {
	v  int64
	ok bool
}

func (n *num) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return nil
		}
		s = strings.TrimSpace(str)
	}
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		n.v, n.ok = i, true
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) {
		return nil // not a number: absent, not an error of the whole output
	}
	switch {
	case f >= math.MaxInt64:
		n.v = math.MaxInt64
	case f <= math.MinInt64:
		n.v = math.MinInt64
	default:
		n.v = int64(f)
	}
	n.ok = true
	return nil
}

// output is the part of smartctl's JSON that is read; everything else is
// ignored.
type output struct {
	Smartctl struct {
		Messages []struct {
			String   string `json:"string"`
			Severity string `json:"severity"`
		} `json:"messages"`
		ExitStatus num `json:"exit_status"`
	} `json:"smartctl"`
	Device struct {
		Protocol string `json:"protocol"`
	} `json:"device"`
	SerialNumber     string `json:"serial_number"`
	LogicalBlockSize num    `json:"logical_block_size"`
	SmartSupport     *struct {
		Available *bool `json:"available"`
	} `json:"smart_support"`
	SmartStatus *struct {
		Passed *bool `json:"passed"`
	} `json:"smart_status"`
	PowerOnTime struct {
		Hours num `json:"hours"`
	} `json:"power_on_time"`
	PowerCycleCount num `json:"power_cycle_count"`
	Temperature     struct {
		Current num `json:"current"`
	} `json:"temperature"`
	ATAAttributes *struct {
		Table []struct {
			ID    num `json:"id"`
			Value num `json:"value"`
			Raw   struct {
				Value num `json:"value"`
			} `json:"raw"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`
	ATADeviceStatistics *struct {
		Pages []struct {
			Number num `json:"number"`
			Table  []struct {
				Offset num `json:"offset"`
				Value  num `json:"value"`
			} `json:"table"`
		} `json:"pages"`
	} `json:"ata_device_statistics"`
	NVMeLog *struct {
		CriticalWarning         num `json:"critical_warning"`
		AvailableSpare          num `json:"available_spare"`
		AvailableSpareThreshold num `json:"available_spare_threshold"`
		PercentageUsed          num `json:"percentage_used"`
		DataUnitsWritten        num `json:"data_units_written"`
		UnsafeShutdowns         num `json:"unsafe_shutdowns"`
		MediaErrors             num `json:"media_errors"`
	} `json:"nvme_smart_health_information_log"`
	SCSIGrownDefects num `json:"scsi_grown_defect_list"`
	SCSIStartStop    struct {
		Cycles num `json:"accumulated_start_stop_cycles"`
	} `json:"scsi_start_stop_cycle_counter"`
	SCSIErrors *struct {
		Read   scsiCounter `json:"read"`
		Write  scsiCounter `json:"write"`
		Verify scsiCounter `json:"verify"`
	} `json:"scsi_error_counter_log"`
}

type scsiCounter struct {
	Uncorrected num `json:"total_uncorrected_errors"`
	Gigabytes   num `json:"gigabytes_processed"`
}

// The ATA attributes that are kept, by id, and what each measures. The ids
// are the common ones; a vendor that uses an id for something else is still
// stored under its id (the source), so nothing is lost by the name.
var ataAttributes = []struct {
	id     int64
	metric string
}{
	{5, "reallocated_sectors"},
	{187, "reported_uncorrectable"},
	{197, "pending_sectors"},
	{198, "offline_uncorrectable"},
	{199, "crc_errors"},
	{241, "lbas_written"},
	// Wear indicators of SSDs (Samsung, Intel, others): the normalized value
	// counts down from 100 as the flash wears.
	{177, "wear_leveling"},
	{231, "wear_leveling"},
	{233, "wear_leveling"},
}

// maxATAAttributes bounds the attribute table that is looked at; ATA has at
// most 30.
const maxATAAttributes = 255

// ErrTooLarge is returned for an output longer than MaxOutput.
var ErrTooLarge = errors.New("the output of smartctl is larger than the limit")

// Parse reads the JSON output of `smartctl --json --all` for one disk. It
// never invents a value: what the output does not have is not in the result.
// An output that cannot be used gives StatusError with the reason; a disk that
// answers but has no S.M.A.R.T. gives StatusNoSmart.
func Parse(out []byte) Disk {
	if len(out) > MaxOutput {
		return Disk{Status: StatusError, Message: ErrTooLarge.Error()}
	}
	out = bytes.TrimSpace(out)
	if len(out) == 0 {
		return Disk{Status: StatusError, Message: "smartctl printed nothing"}
	}
	var o output
	if err := json.Unmarshal(out, &o); err != nil {
		return Disk{Status: StatusError, Message: "the output of smartctl is not JSON this version reads"}
	}
	d := Disk{
		Protocol: clean(o.Device.Protocol, 16),
		Serial:   clean(o.SerialNumber, 64),
	}
	if bs := o.LogicalBlockSize; bs.ok && bs.v > 0 && bs.v <= 1<<20 {
		d.LogicalBlockSize = uint32(bs.v)
	}
	if o.SmartStatus != nil && o.SmartStatus.Passed != nil {
		d.Verdict = "failed"
		if *o.SmartStatus.Passed {
			d.Verdict = "passed"
		}
	}
	add := func(metric, source string, n num) {
		if n.ok {
			d.Values = append(d.Values, Value{Metric: metric, Source: source, Raw: n.v})
		}
	}
	hasData := d.Verdict != ""
	add("power_on_hours", "smartctl:power_on_time.hours", o.PowerOnTime.Hours)
	add("power_cycles", "smartctl:power_cycle_count", o.PowerCycleCount)
	add("temperature_celsius", "smartctl:temperature.current", o.Temperature.Current)
	if a := o.ATAAttributes; a != nil {
		table := a.Table
		if len(table) > maxATAAttributes {
			table = table[:maxATAAttributes]
		}
		for _, want := range ataAttributes {
			for _, row := range table {
				if !row.ID.ok || row.ID.v != want.id {
					continue
				}
				hasData = true
				v := Value{Metric: want.metric, Source: "ata:" + strconv.FormatInt(want.id, 10)}
				if row.Raw.Value.ok {
					v.Raw = row.Raw.Value.v
				}
				if row.Value.ok && row.Value.v > 0 && row.Value.v <= 255 {
					v.Normalized = uint32(row.Value.v)
				}
				d.Values = append(d.Values, v)
				break
			}
		}
		if len(table) > 0 {
			hasData = true
		}
	}
	if ds := o.ATADeviceStatistics; ds != nil {
		for _, page := range ds.Pages {
			if !page.Number.ok || page.Number.v != 7 {
				continue
			}
			for _, row := range page.Table {
				if row.Offset.ok && row.Offset.v == 8 && row.Value.ok {
					hasData = true
					add("percentage_used", "ata:devstat.percentage_used", row.Value)
					break
				}
			}
			break
		}
	}
	if n := o.NVMeLog; n != nil {
		hasData = true
		add("percentage_used", "nvme:percentage_used", n.PercentageUsed)
		add("available_spare", "nvme:available_spare", n.AvailableSpare)
		add("available_spare_threshold", "nvme:available_spare_threshold", n.AvailableSpareThreshold)
		add("data_units_written", "nvme:data_units_written", n.DataUnitsWritten)
		add("media_errors", "nvme:media_errors", n.MediaErrors)
		add("critical_warning", "nvme:critical_warning", n.CriticalWarning)
		add("unsafe_shutdowns", "nvme:unsafe_shutdowns", n.UnsafeShutdowns)
	}
	if o.SCSIGrownDefects.ok {
		hasData = true
		add("reallocated_sectors", "scsi:grown_defect_list", o.SCSIGrownDefects)
	}
	if o.SCSIStartStop.Cycles.ok && !o.PowerCycleCount.ok {
		hasData = true
		add("power_cycles", "scsi:start_stop_cycle_counter.accumulated_start_stop_cycles", o.SCSIStartStop.Cycles)
	}
	if e := o.SCSIErrors; e != nil {
		hasData = true
		add("uncorrected_read_errors", "scsi:error_counter_log.read.total_uncorrected_errors", e.Read.Uncorrected)
		add("uncorrected_write_errors", "scsi:error_counter_log.write.total_uncorrected_errors", e.Write.Uncorrected)
		add("uncorrected_verify_errors", "scsi:error_counter_log.verify.total_uncorrected_errors", e.Verify.Uncorrected)
		add("gigabytes_written", "scsi:error_counter_log.write.gigabytes_processed", e.Write.Gigabytes)
	}
	msg := firstMessage(o)
	switch {
	case hasData:
		d.Status = StatusOK
	case standby(o):
		d.Status, d.Values, d.Message = StatusStandby, nil, "the disk was asleep and was not woken to be read"
	default:
		d.Status, d.Values = StatusNoSmart, nil
		d.Message = msg
		if d.Message == "" {
			d.Message = "the device gives no S.M.A.R.T. data"
		}
	}
	return d
}

// standby reports whether smartctl skipped the disk because it was asleep
// (--nocheck=standby).
func standby(o output) bool {
	for _, m := range o.Smartctl.Messages {
		s := strings.ToUpper(m.String)
		if strings.Contains(s, "STANDBY") || strings.Contains(s, "SLEEP") {
			return true
		}
	}
	return false
}

func firstMessage(o output) string {
	for _, m := range o.Smartctl.Messages {
		if s := clean(m.String, 200); s != "" {
			return s
		}
	}
	return ""
}

// clean keeps printable characters only and at most max runes of them: what
// smartctl prints comes partly from the drive's firmware.
func clean(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n >= max {
			break
		}
		if r == unicode.ReplacementChar || !unicode.IsPrint(r) {
			continue
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

// SameSerial reports whether the serial smartctl read belongs to the disk the
// agent read from /sys: true when either is unknown.
func SameSerial(fromSys, fromSmartctl string) bool {
	a := strings.ToUpper(strings.TrimSpace(fromSys))
	b := strings.ToUpper(strings.TrimSpace(fromSmartctl))
	if a == "" || b == "" {
		return true
	}
	return a == b || strings.HasSuffix(a, b) || strings.HasSuffix(b, a)
}
