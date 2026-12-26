package apt

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// The timer that starts unattended-upgrades on Debian and Ubuntu.
const upgradeTimer = "apt-daily-upgrade.timer"

// UnattendedUpgrades tells whether this machine installs updates by itself
// with unattended-upgrades (#1115). It is on when the program is installed,
// apt's effective configuration asks for it (APT::Periodic::Unattended-Upgrade,
// not switched off by APT::Periodic::Enable) and apt-daily-upgrade.timer is
// enabled and not masked. It changes nothing and needs no privilege: it reads
// apt's configuration with "apt-config dump" and looks at files. It returns
// nil where that cannot be told: a machine without apt, or a reading that
// failed.
func (o Observer) UnattendedUpgrades(ctx context.Context) *bool {
	if !o.Supported() {
		return nil
	}
	off, on := false, true
	if found, err := o.exists("usr/bin/unattended-upgrade"); err != nil {
		return nil
	} else if !found {
		return &off
	}
	out, err := o.runner().Run(ctx, "apt-config", "dump", "APT::Periodic")
	if err != nil {
		return nil
	}
	conf := parseConfigDump(string(out))
	if v := conf["APT::Periodic::Unattended-Upgrade"]; v == "" || v == "0" || conf["APT::Periodic::Enable"] == "0" {
		return &off
	}
	// A unit is masked by a link to /dev/null (or an empty file) that hides the
	// packaged one.
	for _, dir := range []string{"etc/systemd/system", "run/systemd/system"} {
		unit := o.path(filepath.Join(dir, upgradeTimer))
		if target, err := os.Readlink(unit); err == nil && target == os.DevNull {
			return &off
		}
		if fi, err := os.Stat(unit); err == nil && fi.Mode().IsRegular() && fi.Size() == 0 {
			return &off
		}
	}
	for _, dir := range []string{"etc/systemd/system", "run/systemd/system", "usr/lib/systemd/system", "lib/systemd/system"} {
		// The link itself is what enables the unit; it is not followed.
		found, err := o.exists(filepath.Join(dir, "timers.target.wants", upgradeTimer))
		if err != nil {
			return nil
		}
		if found {
			return &on
		}
	}
	return &off
}

// path is a file of this machine, under Root in the tests.
func (o Observer) path(rel string) string {
	return filepath.Join(orDefault(o.Root, "/"), rel)
}

func (o Observer) exists(rel string) (bool, error) {
	_, err := os.Lstat(o.path(rel))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// parseConfigDump reads the lines `Name "value";` of "apt-config dump".
func parseConfigDump(out string) map[string]string {
	conf := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		name, value, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok {
			continue
		}
		conf[name] = strings.Trim(strings.TrimSuffix(value, ";"), `"`)
	}
	return conf
}
