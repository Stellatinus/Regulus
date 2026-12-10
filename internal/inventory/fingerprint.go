package inventory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"sort"
	"strings"
)

// watchedFiles are the files whose size and modification time make the
// fingerprint: a change in one of them is a change of the inventory.
var watchedFiles = []string{
	"/etc/passwd", "/etc/group", "/etc/hostname", "/etc/hosts", "/etc/resolv.conf", "/etc/timezone", "/etc/localtime",
	"/var/lib/dpkg/status", "/var/lib/rpm", "/lib/apk/db/installed",
	"/etc/ssh/sshd_config", "/etc/ssh/sshd_config.d", "/etc/crontab", "/etc/cron.d", "/etc/ufw/ufw.conf",
}

// Fingerprint changes when something the inventory shows changes, and costs
// much less than a collection: the boot, the size and time of a few files,
// the loaded modules, the interfaces with their addresses, the routes, the
// listening ports, the devices and the failed services. The agent compares it
// every few minutes; the hub compares it with the one of the snapshot it
// keeps.
func (c *Collector) Fingerprint(ctx context.Context) string {
	h := sha256.New()
	put := func(parts ...string) {
		for _, p := range parts {
			_, _ = io.WriteString(h, p)
			_, _ = io.WriteString(h, "\x00")
		}
		_, _ = io.WriteString(h, "\n")
	}
	put("v", fmt.Sprint(Version))
	put("boot", c.read("/proc/sys/kernel/random/boot_id"))
	for _, f := range watchedFiles {
		if fi, err := c.stat(f); err == nil {
			put(f, fmt.Sprint(fi.Size()), fmt.Sprint(fi.ModTime().UnixNano()))
		}
	}
	modules, _ := c.readFile("/proc/modules")
	for _, line := range strings.Split(modules, "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			put("mod", f[0])
		}
	}
	if entries, err := c.readDir("/sys/class/net"); err == nil {
		for _, e := range entries {
			base := "/sys/class/net/" + e.Name()
			put("if", e.Name(), c.read(base+"/operstate"), c.read(base+"/address"), c.read(base+"/mtu"))
			if c.Addrs != nil {
				addrs, _ := c.Addrs(e.Name())
				sort.Strings(addrs)
				put(addrs...)
			}
		}
	}
	put("route", c.read("/proc/net/route"))
	for _, k := range c.readListeners(nil) {
		put("listen", k.proto, k.addr.String(), fmt.Sprint(k.port))
	}
	c.dirNames(h, "/sys/bus/pci/devices")
	c.dirNames(h, "/sys/bus/usb/devices")
	c.dirNames(h, "/sys/block")
	if out, err := c.run(ctx, "systemctl", "list-units", "--state=failed", "--plain", "--no-legend", "--no-pager"); err == nil {
		put("failed", string(out))
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

func (c *Collector) dirNames(h hash.Hash, dir string) {
	entries, err := c.readDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		_, _ = io.WriteString(h, dir+"/"+e.Name()+"\n")
	}
}
