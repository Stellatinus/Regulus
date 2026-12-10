package nodeaccess

import (
	"errors"
	"os"
	"strings"
)

// checkPlatform refuses the machines this version cannot set up correctly,
// before anything is changed, with a message that says what to do. The cases
// are listed in docs/node-access.md: a system without systemd (nothing to
// reload sshd with), SELinux in enforcing mode (no policy for the key path)
// and an sshd AppArmor profile in enforce mode.
func checkPlatform(h Host) error {
	if st, err := os.Stat(p(h, "/run/systemd/system")); err != nil || !st.IsDir() {
		return errors.New("this machine does not run systemd, and `regulus node-access enable` needs systemctl to check and reload sshd. Nothing was changed: set SSH access up by hand, or use a machine with systemd")
	}
	if data, err := os.ReadFile(p(h, "/sys/fs/selinux/enforce")); err == nil && strings.TrimSpace(string(data)) == "1" {
		return errors.New("SELinux is enforcing on this machine, and this version has no policy that lets sshd read the key in /etc/regulus/ssh. Nothing was changed: add a policy for that path, or put SELinux in permissive mode for the test, then try again")
	}
	if data, err := os.ReadFile(p(h, "/sys/kernel/security/apparmor/profiles")); err == nil && apparmorEnforces(string(data), "sshd") {
		return errors.New("the AppArmor profile of sshd is in enforce mode, and this version does not add a rule for /etc/regulus/ssh. Nothing was changed: put that profile in complain mode or add the rule, then try again")
	}
	return nil
}

// apparmorEnforces reports whether the profiles text has a profile whose name
// contains name and whose mode is enforce (a line like
// "/usr/sbin/sshd (enforce)").
func apparmorEnforces(profiles, name string) bool {
	for _, line := range strings.Split(profiles, "\n") {
		if strings.Contains(line, name) && strings.Contains(line, "(enforce)") {
			return true
		}
	}
	return false
}
