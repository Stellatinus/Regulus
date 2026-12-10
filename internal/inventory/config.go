package inventory

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

const (
	maxPackages = 6000
	maxServices = 1500
	maxTimers   = 300
	maxCron     = 300
	maxMounts   = 256
)

// sshdKeys are the sshd settings that are shown, by their lowercase name.
// None of them holds a secret.
var sshdKeys = map[string]string{
	"port": "Port", "listenaddress": "ListenAddress", "addressfamily": "AddressFamily",
	"permitrootlogin": "PermitRootLogin", "passwordauthentication": "PasswordAuthentication",
	"pubkeyauthentication": "PubkeyAuthentication", "kbdinteractiveauthentication": "KbdInteractiveAuthentication",
	"challengeresponseauthentication": "ChallengeResponseAuthentication", "permitemptypasswords": "PermitEmptyPasswords",
	"authenticationmethods": "AuthenticationMethods", "usepam": "UsePAM", "x11forwarding": "X11Forwarding",
	"allowtcpforwarding": "AllowTcpForwarding", "allowagentforwarding": "AllowAgentForwarding",
	"gatewayports": "GatewayPorts", "permittunnel": "PermitTunnel", "allowusers": "AllowUsers",
	"allowgroups": "AllowGroups", "denyusers": "DenyUsers", "denygroups": "DenyGroups",
	"maxauthtries": "MaxAuthTries", "maxsessions": "MaxSessions", "logingracetime": "LoginGraceTime",
	"clientaliveinterval": "ClientAliveInterval", "clientalivecountmax": "ClientAliveCountMax",
	"loglevel": "LogLevel", "strictmodes": "StrictModes", "protocol": "Protocol",
	"ciphers": "Ciphers", "macs": "MACs", "kexalgorithms": "KexAlgorithms",
}

// sysctlKeys are the kernel parameters that are shown.
var sysctlKeys = []string{
	"net.ipv4.ip_forward", "net.ipv6.conf.all.forwarding", "net.ipv6.conf.all.disable_ipv6",
	"net.ipv4.tcp_syncookies", "net.ipv4.conf.all.rp_filter", "net.ipv4.conf.all.accept_redirects",
	"net.ipv4.conf.all.send_redirects", "net.ipv4.conf.all.accept_source_route", "net.ipv4.conf.all.log_martians",
	"net.ipv4.icmp_echo_ignore_broadcasts", "net.ipv6.conf.all.accept_redirects", "net.core.somaxconn",
	"kernel.randomize_va_space", "kernel.kptr_restrict", "kernel.dmesg_restrict", "kernel.yama.ptrace_scope",
	"kernel.unprivileged_bpf_disabled", "kernel.sysrq", "kernel.panic", "kernel.pid_max",
	"fs.protected_symlinks", "fs.protected_hardlinks", "fs.protected_fifos", "fs.protected_regular",
	"fs.suid_dumpable", "fs.file-max", "vm.swappiness", "vm.overcommit_memory",
}

// pseudoFS are file system types that are not shown among the mounts.
var pseudoFS = map[string]bool{
	"proc": true, "sysfs": true, "cgroup": true, "cgroup2": true, "devpts": true, "mqueue": true,
	"debugfs": true, "tracefs": true, "securityfs": true, "pstore": true, "bpf": true, "configfs": true,
	"fusectl": true, "hugetlbfs": true, "autofs": true, "binfmt_misc": true, "efivarfs": true,
	"devtmpfs": true, "nsfs": true, "rpc_pipefs": true, "selinuxfs": true,
}

func (c *Collector) config(ctx context.Context, s *section) *agentv1.InventoryConfig {
	cfg := &agentv1.InventoryConfig{}
	c.packages(ctx, s, cfg)
	if c.Pending != nil {
		cfg.PendingReported, cfg.PendingUpdates, cfg.PendingSecurity, cfg.RebootRequired = c.Pending()
	}
	cfg.Services = c.services(ctx, s)
	cfg.Timers = c.timers(ctx, s)
	cfg.Cron = c.cron(s)
	cfg.Firewall = c.firewall(ctx, s)
	cfg.Sshd = c.sshd(s)
	cfg.Mounts = c.mounts(s)
	cfg.Sysctl = map[string]string{}
	for _, k := range sysctlKeys {
		if v := c.read("/proc/sys/" + strings.ReplaceAll(k, ".", "/")); v != "" {
			cfg.Sysctl[k] = cut(strings.Join(strings.Fields(v), " "))
		}
	}
	return cfg
}

func (c *Collector) packages(ctx context.Context, s *section, cfg *agentv1.InventoryConfig) {
	add := func(name, version, arch string) {
		cfg.PackagesTotal++
		if len(cfg.Packages) < maxPackages {
			cfg.Packages = append(cfg.Packages, &agentv1.InventoryPackage{Name: cut(name), Version: cut(version), Arch: cut(arch)})
		}
	}
	switch {
	case c.exists("/var/lib/dpkg/status"):
		cfg.PackageManager = "dpkg"
		var name, version, arch, status string
		flush := func() {
			if name != "" && strings.HasSuffix(status, " installed") {
				add(name, version, arch)
			}
			name, version, arch, status = "", "", "", ""
		}
		err := c.lines("/var/lib/dpkg/status", func(line string) {
			if line == "" {
				flush()
				return
			}
			k, v, ok := strings.Cut(line, ": ")
			if !ok {
				return
			}
			switch k {
			case "Package":
				name = v
			case "Version":
				version = v
			case "Architecture":
				arch = v
			case "Status":
				status = v
			}
		})
		flush()
		s.fileErr("packages", "/var/lib/dpkg/status", err)
	case c.exists("/lib/apk/db/installed"):
		cfg.PackageManager = "apk"
		var name, version, arch string
		err := c.lines("/lib/apk/db/installed", func(line string) {
			switch {
			case line == "":
				if name != "" {
					add(name, version, arch)
				}
				name, version, arch = "", "", ""
			case strings.HasPrefix(line, "P:"):
				name = line[2:]
			case strings.HasPrefix(line, "V:"):
				version = line[2:]
			case strings.HasPrefix(line, "A:"):
				arch = line[2:]
			}
		})
		if name != "" {
			add(name, version, arch)
		}
		s.fileErr("packages", "/lib/apk/db/installed", err)
	case c.exists("/var/lib/rpm"):
		cfg.PackageManager = "rpm"
		out, err := c.run(ctx, "rpm", "-qa", "--qf", `%{NAME}\t%{VERSION}-%{RELEASE}\t%{ARCH}\n`)
		if err != nil {
			s.cmdErr("packages", "rpm -qa", err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Split(line, "\t")
			if len(f) == 3 && f[0] != "" {
				add(f[0], f[1], f[2])
			}
		}
	default:
		s.note(NoteNotSupported, "packages", "")
	}
	sort.Slice(cfg.Packages, func(i, j int) bool { return cfg.Packages[i].Name < cfg.Packages[j].Name })
	if int(cfg.PackagesTotal) > len(cfg.Packages) {
		s.note(NoteTruncated, "packages", strconv.Itoa(int(cfg.PackagesTotal)))
	}
}

func (c *Collector) systemctl(ctx context.Context, s *section, subject string, args ...string) (string, bool) {
	out, err := c.run(ctx, "systemctl", args...)
	if err != nil && len(out) == 0 {
		s.cmdErr(subject, "systemctl "+strings.Join(args, " "), err)
		return "", false
	}
	return string(out), true
}

func (c *Collector) services(ctx context.Context, s *section) []*agentv1.InventoryService {
	units, ok := c.systemctl(ctx, s, "services", "list-units", "--type=service", "--all", "--plain", "--no-legend", "--no-pager")
	if !ok {
		return nil
	}
	byName := map[string]*agentv1.InventoryService{}
	var out []*agentv1.InventoryService
	for _, line := range strings.Split(units, "\n") {
		f := strings.Fields(strings.TrimLeft(line, "●* "))
		if len(f) < 4 || !strings.HasSuffix(f[0], ".service") {
			continue
		}
		if len(out) >= maxServices {
			s.note(NoteTruncated, "services", "")
			break
		}
		svc := &agentv1.InventoryService{Name: cut(f[0]), Load: cut(f[1]), Active: cut(f[2]), Sub: cut(f[3]), Description: cut(strings.Join(f[4:], " "))}
		byName[f[0]] = svc
		out = append(out, svc)
	}
	files, _ := c.systemctl(ctx, s, "services", "list-unit-files", "--type=service", "--no-legend", "--no-pager")
	for _, line := range strings.Split(files, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || !strings.HasSuffix(f[0], ".service") {
			continue
		}
		if svc, ok := byName[f[0]]; ok {
			svc.Enabled = cut(f[1])
		} else if f[1] == "enabled" && len(out) < maxServices && !strings.Contains(f[0], "@.") {
			// Enabled but not loaded now.
			svc := &agentv1.InventoryService{Name: cut(f[0]), Enabled: "enabled", Active: "inactive"}
			out = append(out, svc)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (c *Collector) timers(ctx context.Context, s *section) []*agentv1.InventoryTimer {
	units, ok := c.systemctl(ctx, s, "timers", "list-units", "--type=timer", "--all", "--plain", "--no-legend", "--no-pager")
	if !ok {
		return nil
	}
	var names []string
	for _, line := range strings.Split(units, "\n") {
		f := strings.Fields(strings.TrimLeft(line, "●* "))
		if len(f) >= 1 && strings.HasSuffix(f[0], ".timer") && len(names) < maxTimers {
			names = append(names, f[0])
		}
	}
	if len(names) == 0 {
		return nil
	}
	args := append([]string{"show", "--no-pager", "-p", "Id,Unit,ActiveState,NextElapseUSecRealtime,LastTriggerUSec"}, names...)
	show, ok := c.systemctl(ctx, s, "timers", args...)
	if !ok {
		return nil
	}
	var out []*agentv1.InventoryTimer
	var cur *agentv1.InventoryTimer
	for _, line := range append(strings.Split(show, "\n"), "") {
		if line == "" {
			if cur != nil && cur.Name != "" {
				out = append(out, cur)
			}
			cur = nil
			continue
		}
		if cur == nil {
			cur = &agentv1.InventoryTimer{}
		}
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "Id":
			cur.Name = cut(v)
		case "Unit":
			cur.Unit = cut(v)
		case "ActiveState":
			cur.Active = cut(v)
		case "NextElapseUSecRealtime":
			cur.Next = systemdTime(v)
		case "LastTriggerUSec":
			cur.Last = systemdTime(v)
		}
	}
	return out
}

// systemdTime reads a time as systemctl show prints it ("Thu 2026-12-10
// 06:00:00 UTC", or "@1765346400" with --timestamp=unix); nil for "n/a".
func systemdTime(v string) *timestamppb.Timestamp {
	v = strings.TrimSpace(v)
	if v == "" || v == "n/a" || v == "0" {
		return nil
	}
	if n, ok := strings.CutPrefix(v, "@"); ok {
		if sec, err := strconv.ParseInt(n, 10, 64); err == nil {
			return timestamppb.New(time.Unix(sec, 0))
		}
		return nil
	}
	for _, layout := range []string{"Mon 2006-01-02 15:04:05 MST", "Mon 2006-01-02 15:04:05.000000 MST"} {
		if t, err := time.Parse(layout, v); err == nil {
			return timestamppb.New(t)
		}
	}
	return nil
}

// cron lists the system crontab entries: schedule, user and program. The
// arguments of the command and the variable assignments of a crontab are
// never kept: they can hold credentials.
func (c *Collector) cron(s *section) []*agentv1.InventoryCronJob {
	var out []*agentv1.InventoryCronJob
	parse := func(path string) {
		content, err := c.readFile(path)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				s.fileErr("cron", path, err)
			}
			return
		}
		for _, line := range strings.Split(content, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			f := strings.Fields(line)
			var sched string
			var rest []string
			switch {
			case strings.HasPrefix(f[0], "@") && len(f) >= 3:
				sched, rest = f[0], f[1:]
			case len(f) >= 7 && !strings.Contains(f[0], "="):
				sched, rest = strings.Join(f[:5], " "), f[5:]
			default:
				continue // an assignment (PATH=..., MAILTO=..., or a key), or not an entry
			}
			if len(out) >= maxCron {
				s.note(NoteTruncated, "cron", "")
				return
			}
			out = append(out, &agentv1.InventoryCronJob{Source: path, Schedule: cut(sched), User: cut(rest[0]), Program: cronProgram(rest[1:])})
		}
	}
	parse("/etc/crontab")
	if entries, err := c.readDir("/etc/cron.d"); err == nil {
		for _, e := range entries {
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !strings.Contains(e.Name(), "~") {
				parse("/etc/cron.d/" + e.Name())
			}
		}
	}
	for _, period := range []string{"hourly", "daily", "weekly", "monthly"} {
		dir := "/etc/cron." + period
		entries, err := c.readDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || strings.HasPrefix(e.Name(), ".") || len(out) >= maxCron {
				continue
			}
			out = append(out, &agentv1.InventoryCronJob{Source: dir, Schedule: period, User: "root", Program: cut(dir + "/" + e.Name())})
		}
	}
	// The users' own crontabs are readable by root only.
	if _, err := c.readDir("/var/spool/cron/crontabs"); errors.Is(err, fs.ErrPermission) {
		s.note(NoteNeedsRoot, "user_crontabs", "/var/spool/cron/crontabs")
	}
	return out
}

// cronProgram is the program of a cron command: its first word that is not
// an assignment, and nothing after it.
func cronProgram(words []string) string {
	for _, w := range words {
		if strings.Contains(w, "=") {
			continue
		}
		w = strings.Trim(w, `"'()`)
		// A program is a name or a path, never a value: anything else is dropped.
		if w == "" || strings.ContainsAny(w, "$`;|&<>") {
			return ""
		}
		return cut(w)
	}
	return ""
}

func (c *Collector) firewall(ctx context.Context, s *section) *agentv1.InventoryFirewall {
	fw := &agentv1.InventoryFirewall{RulesState: NoteNeedsGrant}
	s.note(NoteNeedsGrant, "firewall_rules", "")
	active := func(unit string) bool {
		out, _ := c.run(ctx, "systemctl", "is-active", unit)
		return strings.TrimSpace(string(out)) == "active"
	}
	if content, err := c.readFile("/etc/ufw/ufw.conf"); err == nil {
		fw.Tool = "ufw"
		fw.State = "inactive"
		if strings.EqualFold(keyValues(content)["ENABLED"], "yes") {
			fw.State = "active"
		}
		return fw
	}
	for _, t := range []string{"firewalld", "nftables", "iptables", "netfilter-persistent"} {
		if active(t) {
			fw.Tool, fw.State = strings.TrimPrefix(t, "netfilter-persistent"), "active"
			if fw.Tool == "" {
				fw.Tool = "iptables"
			}
			return fw
		}
	}
	fw.Tool, fw.State = "none", "unknown"
	return fw
}

// sshd reads the allowlisted settings of /etc/ssh/sshd_config and the files
// it includes. As sshd does, the first value of a setting wins. A Match block
// ends the reading of a file: its settings apply to some connections only.
func (c *Collector) sshd(s *section) map[string]string {
	out := map[string]string{}
	var read func(path string, depth int)
	read = func(path string, depth int) {
		content, err := c.readFile(path)
		if err != nil {
			if path == "/etc/ssh/sshd_config" && errors.Is(err, fs.ErrNotExist) {
				s.note(NoteNotFound, "sshd", path)
				return
			}
			s.fileErr("sshd", path, err)
			return
		}
		for _, line := range strings.Split(content, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			key, value, _ := strings.Cut(strings.Replace(line, "=", " ", 1), " ")
			key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
			switch {
			case key == "match":
				s.note(NoteNotSupported, "sshd_match", path)
				return
			case key == "include" && depth < 3:
				for _, pattern := range strings.Fields(value) {
					if !strings.HasPrefix(pattern, "/") {
						pattern = "/etc/ssh/" + pattern
					}
					// Only files under /etc/ssh are read.
					if !strings.HasPrefix(filepath.Clean(pattern), "/etc/ssh/") {
						continue
					}
					matches, _ := filepath.Glob(c.path(pattern))
					sort.Strings(matches)
					for _, m := range matches {
						rel := m
						if c.Root != "" && c.Root != "/" {
							rel = strings.TrimPrefix(m, filepath.Clean(c.Root))
						}
						if isSSHSecretFile(rel) {
							continue
						}
						read(rel, depth+1)
					}
				}
			default:
				if name, ok := sshdKeys[key]; ok {
					if _, set := out[name]; !set {
						out[name] = cut(value)
					}
				}
			}
		}
	}
	read("/etc/ssh/sshd_config", 0)
	if len(out) == 0 {
		return nil
	}
	return out
}

// isSSHSecretFile tells the files under /etc/ssh that are never opened, even
// when an Include names them: host keys and moduli.
func isSSHSecretFile(p string) bool {
	base := filepath.Base(p)
	return strings.Contains(base, "_key") && !strings.HasSuffix(base, ".pub") || base == "moduli"
}

func (c *Collector) mounts(s *section) []*agentv1.InventoryMount {
	content, err := c.readFile("/proc/self/mounts")
	if err != nil {
		s.fileErr("mounts", "/proc/self/mounts", err)
		return nil
	}
	var out []*agentv1.InventoryMount
	for _, line := range strings.Split(content, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || pseudoFS[f[2]] {
			continue
		}
		if len(out) >= maxMounts {
			s.note(NoteTruncated, "mounts", "")
			break
		}
		out = append(out, &agentv1.InventoryMount{Device: cut(unescapeMount(f[0])), Mountpoint: cut(unescapeMount(f[1])), Fstype: cut(f[2]), Options: cut(safeOptions(f[3]))})
	}
	return out
}

// safeOptions drops the value of any mount option that could be a
// credential (a network file system's password, a key, a token).
func safeOptions(opts string) string {
	parts := strings.Split(opts, ",")
	out := parts[:0]
	for _, p := range parts {
		k, _, hasValue := strings.Cut(p, "=")
		lk := strings.ToLower(k)
		if hasValue {
			for _, bad := range []string{"pass", "cred", "secret", "token", "key", "auth", "user", "domain"} {
				if strings.Contains(lk, bad) {
					p = k + "=<hidden>"
					break
				}
			}
		}
		out = append(out, p)
	}
	return strings.Join(out, ",")
}
