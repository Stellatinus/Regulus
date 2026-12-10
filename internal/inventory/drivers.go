package inventory

import (
	"strconv"
	"strings"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

const maxModules = 1024

func (c *Collector) drivers(s *section, hw *agentv1.InventoryHardware) *agentv1.InventoryDrivers {
	out := &agentv1.InventoryDrivers{}
	content, err := c.readFile("/proc/modules")
	if err != nil {
		// A kernel without modules has no /proc/modules: that is not a failure.
		s.fileErr("modules", "/proc/modules", err)
	}
	for _, line := range strings.Split(content, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		if len(out.Modules) >= maxModules {
			s.note(NoteTruncated, "modules", "")
			break
		}
		m := &agentv1.InventoryModule{Name: cut(f[0]), State: cut(f[4])}
		m.SizeBytes, _ = strconv.ParseUint(f[1], 10, 64)
		if n, err := strconv.ParseUint(f[2], 10, 32); err == nil {
			m.UsedBy = uint32(n)
		}
		m.Version = cut(c.read("/sys/module/" + f[0] + "/version"))
		m.Srcversion = cut(c.read("/sys/module/" + f[0] + "/srcversion"))
		out.Modules = append(out.Modules, m)
	}
	for _, d := range hw.GetPci() {
		dd := &agentv1.InventoryDeviceDriver{Bus: "pci", Slot: d.Slot, Driver: d.Driver, Description: describe(d)}
		if d.Driver != "" {
			dd.DriverVersion = c.driverVersion("/sys/bus/pci/drivers/" + d.Driver)
		}
		// NVMe controllers report their firmware.
		if nv, err := c.readDir("/sys/bus/pci/devices/" + d.Slot + "/nvme"); err == nil && len(nv) > 0 {
			dd.Firmware = cut(c.read("/sys/bus/pci/devices/" + d.Slot + "/nvme/" + nv[0].Name() + "/firmware_rev"))
		}
		out.Devices = append(out.Devices, dd)
	}
	for _, d := range hw.GetUsb() {
		dd := &agentv1.InventoryDeviceDriver{Bus: "usb", Slot: d.Slot, Driver: d.Driver, Description: describe(d)}
		if d.Driver != "" {
			dd.DriverVersion = c.driverVersion("/sys/bus/usb/drivers/" + d.Driver)
		}
		out.Devices = append(out.Devices, dd)
	}
	return out
}

// driverVersion is the version of the module behind a driver, where it has
// one (built-in drivers and most in-tree modules do not).
func (c *Collector) driverVersion(driverPath string) string {
	mod := c.readlinkBase(driverPath + "/module")
	if mod == "" {
		return ""
	}
	return cut(c.read("/sys/module/" + mod + "/version"))
}

func describe(d *agentv1.InventoryDevice) string {
	name := strings.TrimSpace(d.Vendor + " " + d.Product)
	if name == "" {
		name = d.ClassName
	}
	return cut(name + " [" + d.VendorId + ":" + d.DeviceId + "]")
}
