package hostsync

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
)

const (
	netlinkDropInFile = "20-regulus-netlink.conf"
	netlinkDropInMark = "# Written by `regulus host-sync` for interface address discovery (#1277). Delete this file to undo it."
	netlinkDropInBody = netlinkDropInMark + "\n[Service]\nRestrictAddressFamilies=AF_NETLINK\n"
)

// syncNetlink ensures regulus.service (on a hub) and regulus-agent.service (on
// an agent) allow AF_NETLINK so net.Interfaces() can read interface addresses
// (#1277, UPD-1). It writes a drop-in only when the installed unit lacks
// AF_NETLINK and no administrator drop-in already sets RestrictAddressFamilies
// (UPD-6), and removes its own drop-in once a package upgrade brings AF_NETLINK.
func syncNetlink(ctx context.Context, o Options, isHub, isAgent bool, sc scope, note func(string, ...any), fail func(error)) {
	if !sc.all {
		return
	}
	var units []string
	if isHub {
		units = append(units, hubService)
	}
	if isAgent {
		units = append(units, "regulus-agent.service")
	}
	reloaded := false
	for _, name := range units {
		unitData, ok := readFirstUnit(o.UnitDirs, name)
		if !ok {
			continue
		}
		dropDir := filepath.Join(o.WriteDir, name+".d")
		dropPath := filepath.Join(dropDir, netlinkDropInFile)
		if unitAllowsNetlink(unitData) {
			if existing, err := os.ReadFile(dropPath); err == nil && bytes.HasPrefix(existing, []byte(netlinkDropInMark+"\n")) {
				if err := os.Remove(dropPath); err != nil {
					fail(err)
				} else {
					reloaded = true
					note("removed obsolete %s", dropPath)
				}
			}
			continue
		}
		if existing, err := os.ReadFile(dropPath); err == nil {
			if !bytes.HasPrefix(existing, []byte(netlinkDropInMark+"\n")) || string(existing) == netlinkDropInBody {
				continue
			}
		} else if hasForeignRestrictAddressFamilies(dropDir) {
			continue
		}
		if err := writeFile(dropPath, []byte(netlinkDropInBody), 0o644); err != nil {
			fail(err)
			continue
		}
		reloaded = true
		note("wrote %s", dropPath)
	}
	if reloaded {
		if err := o.Run(ctx, "systemctl", "daemon-reload"); err != nil {
			fail(err)
		}
	}
}

func readFirstUnit(dirs []string, name string) ([]byte, bool) {
	for _, d := range dirs {
		if data, err := os.ReadFile(filepath.Join(d, name)); err == nil {
			return data, true
		}
	}
	return nil, false
}

func unitAllowsNetlink(data []byte) bool {
	for _, line := range strings.Split(string(data), "\n") {
		l := strings.TrimSpace(line)
		if !strings.HasPrefix(l, "RestrictAddressFamilies=") {
			continue
		}
		vals := strings.Fields(strings.TrimPrefix(l, "RestrictAddressFamilies="))
		for _, v := range vals {
			if v == "AF_NETLINK" {
				return true
			}
		}
	}
	return false
}

func hasForeignRestrictAddressFamilies(dropDir string) bool {
	ents, err := os.ReadDir(dropDir)
	if err != nil {
		return false
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".conf") || e.Name() == netlinkDropInFile {
			continue
		}
		if data, err := os.ReadFile(filepath.Join(dropDir, e.Name())); err == nil && bytes.Contains(data, []byte("RestrictAddressFamilies=")) {
			return true
		}
	}
	return false
}
