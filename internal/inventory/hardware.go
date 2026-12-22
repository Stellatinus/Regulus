package inventory

import (
	"context"
	"errors"
	"io/fs"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

const (
	maxBlockDevices = 512
	maxDevices      = 512
	maxCPUFlags     = 256
)

// dmiFields are the files of /sys/class/dmi/id that are read. Most serial
// numbers and the UUID are readable by root only; they are tried, and a note
// says which were not readable.
var dmiFields = []string{
	"sys_vendor", "product_name", "product_version", "product_family", "product_sku", "product_serial", "product_uuid",
	"board_vendor", "board_name", "board_version", "board_serial", "board_asset_tag",
	"bios_vendor", "bios_version", "bios_date", "bios_release",
	"chassis_vendor", "chassis_type", "chassis_version", "chassis_serial", "chassis_asset_tag",
}

func (c *Collector) hardware(ctx context.Context, s *section) *agentv1.InventoryHardware {
	hw := &agentv1.InventoryHardware{Arch: runtime.GOARCH, Container: cut(c.Container)}
	c.cpu(s, hw)
	meminfo, err := c.readFile("/proc/meminfo")
	if err != nil {
		s.fileErr("memory", "/proc/meminfo", err)
	}
	hw.MemoryBytes = meminfoBytes(meminfo, "MemTotal:")
	hw.SwapBytes = meminfoBytes(meminfo, "SwapTotal:")
	hw.BlockDevices = c.blockDevices(s)
	hw.Pci = c.pciDevices(s)
	hw.Usb = c.usbDevices(s)
	hw.Dmi = c.dmi(s)
	hw.Virtualization = c.virtualization(ctx, hw)
	hw.Cloud = cloudOf(hw.Dmi)

	stat, _ := c.readFile("/proc/stat")
	for _, line := range strings.Split(stat, "\n") {
		if v, ok := strings.CutPrefix(line, "btime "); ok {
			if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && n > 0 {
				hw.BootTime = timestamppb.New(time.Unix(n, 0))
			}
		}
	}
	hw.BootId = cut(c.read("/proc/sys/kernel/random/boot_id"))
	hw.Kernel = cut(c.read("/proc/sys/kernel/osrelease"))
	osr, err := c.readFile("/etc/os-release")
	if err != nil {
		osr, _ = c.readFile("/usr/lib/os-release")
	}
	kv := keyValues(osr)
	hw.OsName, hw.OsId, hw.OsVersion = cut(kv["PRETTY_NAME"]), cut(kv["ID"]), cut(kv["VERSION_ID"])
	if hw.OsName == "" {
		hw.OsName = cut(kv["NAME"])
	}
	hw.Timezone = c.timezone()
	hw.Locale = c.locale()
	return hw
}

// keyValues reads KEY=value lines (os-release, locale files), unquoting the
// values.
func keyValues(content string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.HasPrefix(k, "#") {
			continue
		}
		out[k] = strings.Trim(v, `"'`)
	}
	return out
}

func meminfoBytes(content, key string) uint64 {
	for _, line := range strings.Split(content, "\n") {
		if rest, ok := strings.CutPrefix(line, key); ok {
			f := strings.Fields(rest)
			if len(f) > 0 {
				if kb, err := strconv.ParseUint(f[0], 10, 64); err == nil {
					return kb * 1024
				}
			}
		}
	}
	return 0
}

func (c *Collector) cpu(s *section, hw *agentv1.InventoryHardware) {
	content, err := c.readFile("/proc/cpuinfo")
	if err != nil {
		s.fileErr("cpu", "/proc/cpuinfo", err)
		return
	}
	cores := map[string]bool{}
	sockets := map[string]bool{}
	var phys string
	for _, line := range strings.Split(content, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "processor":
			hw.CpuThreads++
		case "model name", "Model":
			if hw.CpuModel == "" {
				hw.CpuModel = cut(v)
			}
		case "vendor_id", "CPU implementer":
			if hw.CpuVendor == "" {
				hw.CpuVendor = cut(v)
			}
		case "flags", "Features":
			if len(hw.CpuFlags) == 0 {
				for _, f := range strings.Fields(v) {
					if len(hw.CpuFlags) < maxCPUFlags {
						hw.CpuFlags = append(hw.CpuFlags, cut(f))
					}
				}
			}
		case "physical id":
			phys = v
			sockets[v] = true
		case "core id":
			cores[phys+"/"+v] = true
		}
	}
	hw.CpuSockets = uint32(len(sockets)) //nolint:gosec // a small count
	hw.CpuCores = uint32(len(cores))     //nolint:gosec // a small count
	if hw.CpuCores == 0 {
		// ARM and some virtual machines do not say: count each CPU as a core.
		hw.CpuCores = hw.CpuThreads
	}
	if hw.CpuSockets == 0 && hw.CpuThreads > 0 {
		hw.CpuSockets = 1
	}
}

// mountsByDevice maps "/dev/<name>" to its first mount point and type.
func (c *Collector) mountsByDevice() map[string][2]string {
	out := map[string][2]string{}
	content, _ := c.readFile("/proc/self/mounts")
	for _, line := range strings.Split(content, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || !strings.HasPrefix(f[0], "/dev/") {
			continue
		}
		if _, ok := out[f[0]]; !ok {
			out[f[0]] = [2]string{unescapeMount(f[1]), f[2]}
		}
	}
	return out
}

// unescapeMount undoes the octal escapes of /proc/self/mounts (\040 for a
// space).
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// udevFS is the file system type udev found on a block device
// (/run/udev/data/b<major>:<minor>, readable without privileges).
func (c *Collector) udevFS(sysPath string) string {
	dev := c.read(sysPath + "/dev")
	if dev == "" {
		return ""
	}
	content, _ := c.readFile("/run/udev/data/b" + dev)
	for _, line := range strings.Split(content, "\n") {
		if v, ok := strings.CutPrefix(line, "E:ID_FS_TYPE="); ok {
			return cut(v)
		}
	}
	return ""
}

func (c *Collector) blockDevices(s *section) []*agentv1.InventoryBlockDevice {
	entries, err := c.readDir("/sys/block")
	if err != nil {
		s.fileErr("block_devices", "/sys/block", err)
		return nil
	}
	mounts := c.mountsByDevice()
	var out []*agentv1.InventoryBlockDevice
	add := func(d *agentv1.InventoryBlockDevice, sysPath string) {
		if m, ok := mounts["/dev/"+d.Name]; ok {
			d.Mountpoint, d.Filesystem = cut(m[0]), cut(m[1])
		}
		if d.Filesystem == "" {
			d.Filesystem = c.udevFS(sysPath)
		}
		out = append(out, d)
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "loop") || strings.HasPrefix(name, "ram") {
			continue
		}
		if len(out) >= maxBlockDevices {
			s.note(NoteTruncated, "block_devices", "")
			break
		}
		base := "/sys/block/" + name
		d := &agentv1.InventoryBlockDevice{
			Name:       cut(name),
			Type:       "disk",
			SizeBytes:  sectors(c.read(base + "/size")),
			Model:      cut(strings.TrimSpace(c.read(base + "/device/model"))),
			Rotational: c.read(base+"/queue/rotational") == "1",
			Removable:  c.read(base+"/removable") == "1",
			Firmware:   cut(c.read(base + "/device/firmware_rev")),
		}
		if d.Firmware == "" {
			d.Firmware = cut(c.read(base + "/device/rev"))
		}
		add(d, base)
		parts, _ := c.readDir(base)
		for _, p := range parts {
			if !strings.HasPrefix(p.Name(), name) || !c.exists(base+"/"+p.Name()+"/partition") {
				continue
			}
			pb := base + "/" + p.Name()
			add(&agentv1.InventoryBlockDevice{Name: cut(p.Name()), Type: "part", Parent: cut(name), SizeBytes: sectors(c.read(pb + "/size"))}, pb)
		}
	}
	return out
}

func sectors(s string) uint64 {
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || n > 1<<53 {
		return 0
	}
	return n * 512
}

// pciClassNames name the base classes of the PCI class code.
var pciClassNames = map[string]string{
	"01": "storage", "02": "network", "03": "display", "04": "multimedia", "05": "memory",
	"06": "bridge", "07": "communication", "08": "system", "09": "input", "0c": "serial",
	"0d": "wireless", "10": "encryption", "11": "signal", "12": "accelerator",
}

func (c *Collector) pciDevices(s *section) []*agentv1.InventoryDevice {
	entries, err := c.readDir("/sys/bus/pci/devices")
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.fileErr("pci", "/sys/bus/pci/devices", err)
		}
		return nil
	}
	pciIDs := c.loadIDs("/usr/share/misc/pci.ids", "/usr/share/hwdata/pci.ids")
	var out []*agentv1.InventoryDevice
	for _, e := range entries {
		if len(out) >= maxDevices {
			s.note(NoteTruncated, "pci", strconv.Itoa(len(entries)))
			break
		}
		base := "/sys/bus/pci/devices/" + e.Name()
		class := strings.TrimPrefix(c.read(base+"/class"), "0x")
		if len(class) >= 4 {
			class = class[:4]
		}
		d := &agentv1.InventoryDevice{
			Slot:     cut(e.Name()),
			VendorId: cut(strings.TrimPrefix(c.read(base+"/vendor"), "0x")),
			DeviceId: cut(strings.TrimPrefix(c.read(base+"/device"), "0x")),
			Class:    cut(class),
			Driver:   cut(c.readlinkBase(base + "/driver")),
		}
		d.Vendor, d.Product = pciIDs.lookup(d.VendorId, d.DeviceId)
		if d.Vendor == "" || d.Product == "" {
			uv, up := c.udevNames("+pci:" + e.Name())
			if d.Vendor == "" {
				d.Vendor = uv
			}
			if d.Product == "" {
				d.Product = up
			}
		}
		d.ClassName = "other"
		if len(class) >= 2 {
			if n, ok := pciClassNames[strings.ToLower(class[:2])]; ok {
				d.ClassName = n
			}
			if strings.EqualFold(class, "0c03") {
				d.ClassName = "usb"
			}
			if strings.HasPrefix(strings.ToLower(class), "0403") {
				d.ClassName = "audio"
			}
		}
		out = append(out, d)
	}
	return out
}

// usbClassNames name the USB device and interface classes.
var usbClassNames = map[string]string{
	"01": "audio", "02": "communication", "03": "input", "06": "image", "07": "printer",
	"08": "storage", "09": "hub", "0a": "communication", "0b": "smartcard", "0e": "video",
	"e0": "wireless", "ef": "other", "ff": "vendor",
}

func (c *Collector) usbDevices(s *section) []*agentv1.InventoryDevice {
	entries, err := c.readDir("/sys/bus/usb/devices")
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.fileErr("usb", "/sys/bus/usb/devices", err)
		}
		return nil
	}
	// The interfaces ("1-2:1.0") carry the drivers that matter; the device
	// itself is bound to the generic "usb" driver.
	ifDriver := map[string]string{}
	ifClass := map[string]string{}
	for _, e := range entries {
		dev, _, ok := strings.Cut(e.Name(), ":")
		if !ok {
			continue
		}
		base := "/sys/bus/usb/devices/" + e.Name()
		if drv := c.readlinkBase(base + "/driver"); drv != "" && ifDriver[dev] == "" {
			ifDriver[dev] = drv
		}
		if cl := c.read(base + "/bInterfaceClass"); cl != "" && ifClass[dev] == "" {
			ifClass[dev] = cl
		}
	}
	usbIDs := c.loadIDs("/usr/share/misc/usb.ids", "/usr/share/hwdata/usb.ids")
	var out []*agentv1.InventoryDevice
	for _, e := range entries {
		if strings.Contains(e.Name(), ":") {
			continue
		}
		base := "/sys/bus/usb/devices/" + e.Name()
		vendor := c.read(base + "/idVendor")
		if vendor == "" {
			continue
		}
		if len(out) >= maxDevices {
			s.note(NoteTruncated, "usb", "")
			break
		}
		class := c.read(base + "/bDeviceClass")
		if class == "00" || class == "" {
			class = ifClass[e.Name()]
		}
		d := &agentv1.InventoryDevice{
			Slot:     cut(e.Name()),
			VendorId: cut(vendor),
			DeviceId: cut(c.read(base + "/idProduct")),
			Class:    cut(class),
			Vendor:   cut(c.read(base + "/manufacturer")),
			Product:  cut(c.read(base + "/product")),
			Serial:   cut(c.read(base + "/serial")),
			Driver:   cut(ifDriver[e.Name()]),
		}
		if d.Vendor == "" || d.Product == "" {
			uv, up := usbIDs.lookup(d.VendorId, d.DeviceId)
			if d.Vendor == "" {
				d.Vendor = uv
			}
			if d.Product == "" {
				d.Product = up
			}
		}
		d.ClassName = "other"
		if n, ok := usbClassNames[strings.ToLower(class)]; ok {
			d.ClassName = n
		}
		if d.Driver == "" {
			d.Driver = cut(c.readlinkBase(base + "/driver"))
		}
		out = append(out, d)
	}
	return out
}

func (c *Collector) dmi(s *section) map[string]string {
	out := map[string]string{}
	var denied []string
	if _, err := c.stat("/sys/class/dmi/id"); err == nil {
		for _, f := range dmiFields {
			v, err := c.readFile("/sys/class/dmi/id/" + f)
			switch {
			case errors.Is(err, fs.ErrPermission):
				denied = append(denied, f)
			case err == nil:
				if v = strings.TrimSpace(v); v != "" {
					out[f] = cut(v)
				}
			}
		}
	}
	// Single-board computers have no DMI; the device tree names them.
	if m := strings.TrimRight(c.read("/proc/device-tree/model"), "\x00"); m != "" {
		out["device_tree_model"] = cut(m)
	}
	if sn := strings.TrimRight(c.read("/proc/device-tree/serial-number"), "\x00"); sn != "" {
		out["device_tree_serial"] = cut(sn)
	}
	if len(denied) > 0 {
		sort.Strings(denied)
		s.note(NoteNeedsRoot, "dmi_serial", strings.Join(denied, ", "))
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (c *Collector) virtualization(ctx context.Context, hw *agentv1.InventoryHardware) string {
	if out, err := c.run(ctx, "systemd-detect-virt", "--vm"); len(out) > 0 {
		// It exits 1 and prints "none" on bare metal.
		if v := strings.TrimSpace(string(out)); v != "" && (err == nil || v == "none") {
			return cut(v)
		}
	}
	if t := c.read("/sys/hypervisor/type"); t != "" {
		return cut(t)
	}
	hyper := false
	for _, f := range hw.CpuFlags {
		if f == "hypervisor" {
			hyper = true
		}
	}
	vendor := strings.ToLower(hw.Dmi["sys_vendor"] + " " + hw.Dmi["product_name"])
	switch {
	case strings.Contains(vendor, "qemu"), strings.Contains(vendor, "kvm"), strings.Contains(vendor, "amazon ec2"), strings.Contains(vendor, "google"):
		return "kvm"
	case strings.Contains(vendor, "vmware"):
		return "vmware"
	case strings.Contains(vendor, "microsoft") && strings.Contains(vendor, "virtual"):
		return "microsoft"
	case strings.Contains(vendor, "virtualbox"), strings.Contains(vendor, "innotek"):
		return "oracle"
	case strings.Contains(vendor, "xen"):
		return "xen"
	case hyper:
		return "other"
	case len(hw.CpuFlags) > 0:
		return "none"
	}
	return ""
}

// cloudOf names the cloud from what the firmware tables say.
func cloudOf(dmi map[string]string) string {
	all := strings.ToLower(dmi["sys_vendor"] + "|" + dmi["product_name"] + "|" + dmi["product_version"] + "|" + dmi["bios_vendor"] + "|" + dmi["chassis_asset_tag"] + "|" + dmi["board_vendor"])
	switch {
	case strings.Contains(all, "amazon"):
		return "aws"
	case strings.Contains(all, "google"):
		return "gcp"
	case dmi["chassis_asset_tag"] == "7783-7084-3265-9085-8269-3286-77":
		return "azure"
	case strings.Contains(all, "digitalocean"):
		return "digitalocean"
	case strings.Contains(all, "hetzner"):
		return "hetzner"
	case strings.Contains(all, "oraclecloud"):
		return "oracle"
	case strings.Contains(all, "openstack"):
		return "openstack"
	}
	return ""
}

func (c *Collector) timezone() string {
	if tz := c.read("/etc/timezone"); tz != "" {
		return cut(tz)
	}
	t := c.readlink("/etc/localtime")
	if _, after, ok := strings.Cut(t, "zoneinfo/"); ok {
		return cut(after)
	}
	return ""
}

func (c *Collector) locale() string {
	for _, p := range []string{"/etc/default/locale", "/etc/locale.conf"} {
		content, err := c.readFile(p)
		if err != nil {
			continue
		}
		if v := keyValues(content)["LANG"]; v != "" {
			return cut(v)
		}
	}
	return ""
}
