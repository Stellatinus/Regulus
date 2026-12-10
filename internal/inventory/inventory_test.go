package inventory

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// fakeRoot builds a machine in a directory: what the collector should read,
// and, next to it, everything it must never read or send.
func fakeRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	w := func(p, content string) {
		t.Helper()
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(target, p string) {
		t.Helper()
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, full); err != nil {
			t.Fatal(err)
		}
	}
	// Accounts. bob has an old-style hash in /etc/passwd itself.
	w("/etc/passwd", "root:x:0:0:root:/root:/bin/bash\n"+
		"daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin\n"+
		"alice:x:1000:1000:Alice Person,,,:/home/alice:/bin/bash\n"+
		"bob:$6$PASSWDHASHSECRET$abc:1001:1001:Bob:/home/bob:/bin/zsh\n")
	w("/etc/group", "root:x:0:\nsudo:x:27:alice\ndocker:GROUPPWSECRET:999:alice,bob\nalice:x:1000:\nbob:x:1001:\n")
	w("/etc/login.defs", "# comment\nUID_MIN 1000\nENCRYPT_METHOD SHA512\n")
	// Last login of alice (uid 1000).
	rec := make([]byte, lastlogRecord*1001)
	binary.LittleEndian.PutUint32(rec[1000*lastlogRecord:], uint32(time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC).Unix()))
	copy(rec[1000*lastlogRecord+4:], "pts/0")
	copy(rec[1000*lastlogRecord+36:], "192.0.2.50")
	w("/var/log/lastlog", string(rec))

	// Never to be read or sent.
	w("/etc/shadow", "alice:$6$SHADOWHASHSECRET$xyz:19000:0:99999:7:::\n")
	w("/etc/gshadow", "sudo:GSHADOWSECRET::alice\n")
	w("/etc/sudoers", "alice ALL=(ALL) NOPASSWD: SUDOERSSECRET\n")
	w("/etc/sudoers.d/extra", "bob ALL=(ALL) SUDOERSDSECRET\n")
	w("/etc/ssh/ssh_host_ed25519_key", "-----BEGIN OPENSSH PRIVATE KEY-----\nHOSTKEYSECRET\n")
	w("/etc/ssh/ssh_host_ed25519_key.pub", "ssh-ed25519 AAAA host\n")
	w("/root/.bash_history", "mysql -pHISTORYSECRET\n")
	w("/home/alice/.bash_history", "export TOKEN=HISTORYSECRET2\n")
	w("/home/alice/.ssh/id_ed25519", "USERKEYSECRET\n")
	w("/proc/4242/environ", "API_TOKEN=ENVIRONSECRET\x00")
	w("/proc/4242/cmdline", "app\x00--password\x00CMDLINESECRET\x00")
	w("/proc/4242/comm", "myapp\n")
	w("/proc/4243/environ", "X=ENVIRONSECRET2\x00")
	w("/proc/4243/comm", "other\n")

	// sshd: the main file includes a directory; one setting is in it, and a
	// Match block ends the file.
	w("/etc/ssh/sshd_config", "Include /etc/ssh/sshd_config.d/*.conf\n#PermitRootLogin yes\nPort 2222\nPasswordAuthentication yes\nHostKey /etc/ssh/ssh_host_ed25519_key\nMatch User alice\n  X11Forwarding yes\n")
	w("/etc/ssh/sshd_config.d/50-local.conf", "PasswordAuthentication no\nPermitRootLogin prohibit-password\n")

	// Cron: an assignment that holds a key, and a command whose arguments hold
	// a token.
	w("/etc/crontab", "SHELL=/bin/sh\nAPI_KEY=CRONENVSECRET\n17 * * * * root cd / && run-parts --report /etc/cron.hourly\n")
	w("/etc/cron.d/backup", "MAILTO=root\n*/5 * * * * alice /usr/local/bin/push --token CRONARGSECRET\n@reboot root /usr/bin/curl -H 'Authorization: Bearer CRONARGSECRET2' https://x\n")
	w("/etc/cron.daily/logrotate", "#!/bin/sh\n")
	w("/etc/cron.daily/.placeholder", "")

	// Network.
	w("/proc/sys/kernel/hostname", "web1\n")
	w("/etc/hosts", "127.0.0.1 localhost\n127.0.1.1 web1.example.org web1\n")
	w("/etc/resolv.conf", "nameserver 127.0.0.53\nsearch example.org\n")
	w("/run/systemd/resolve/resolv.conf", "nameserver 192.0.2.1\nnameserver 2001:db8::1\nsearch example.org corp.example\n")
	w("/sys/class/net/lo/operstate", "unknown\n")
	w("/sys/class/net/lo/address", "00:00:00:00:00:00\n")
	w("/sys/class/net/lo/mtu", "65536\n")
	w("/sys/class/net/lo/type", "772\n")
	w("/sys/class/net/eth0/operstate", "up\n")
	w("/sys/class/net/eth0/address", "52:54:00:12:34:56\n")
	w("/sys/class/net/eth0/mtu", "1500\n")
	w("/sys/class/net/eth0/speed", "1000\n")
	w("/sys/class/net/eth0/type", "1\n")
	w("/sys/bus/pci/drivers/e1000e/.keep", "")
	link("../../../bus/pci/drivers/e1000e", "/sys/class/net/eth0/device/driver")
	w("/proc/net/route", "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n"+
		"eth0\t00000000\t0102000A\t0003\t0\t0\t100\t00000000\t0\t0\t0\n"+
		"eth0\t0002000A\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0\n")
	w("/proc/net/ipv6_route", "00000000000000000000000000000000 00 00000000000000000000000000000000 00 fe800000000000000000000000000001 00000400 00000001 00000000 00000003 eth0\n"+
		"00000000000000000000000000000001 80 00000000000000000000000000000000 00 00000000000000000000000000000000 00000000 00000002 00000000 80200001 lo\n")
	// One TCP listener on 0.0.0.0:22 (root's), one on 127.0.0.1:8080 owned by
	// the agent's own process 4242, one established connection (not shown).
	w("/proc/net/tcp", "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"+
		"   0: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 111 1\n"+
		"   1: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 222 1\n"+
		"   2: 0100007F:1F90 0100007F:A000 01 00000000:00000000 00:00000000 00000000  1000        0 333 1\n")
	w("/proc/net/udp6", "  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops\n"+
		"   0: 00000000000000000000000000000000:0035 00000000000000000000000000000000:0000 07 00000000:00000000 00:00000000 00000000   101        0 444 2\n")
	link("socket:[222]", "/proc/4242/fd/3")
	link("/dev/null", "/proc/4242/fd/0")
	// Process 4243's descriptors are not readable (another user's).
	if err := os.MkdirAll(filepath.Join(root, "/proc/4243/fd"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, "/proc/4243/fd"), 0o755) })

	// Hardware.
	w("/proc/cpuinfo", "processor\t: 0\nvendor_id\t: GenuineIntel\nmodel name\t: Intel(R) Xeon(R) CPU\nphysical id\t: 0\ncore id\t: 0\nflags\t\t: fpu sse2 hypervisor\n\n"+
		"processor\t: 1\nvendor_id\t: GenuineIntel\nmodel name\t: Intel(R) Xeon(R) CPU\nphysical id\t: 0\ncore id\t: 1\nflags\t\t: fpu sse2 hypervisor\n\n")
	w("/proc/meminfo", "MemTotal:        2048000 kB\nSwapTotal:       1024000 kB\n")
	w("/proc/stat", "cpu 1 2 3\nbtime 1765000000\n")
	w("/proc/sys/kernel/random/boot_id", "b00710\n")
	w("/proc/sys/kernel/osrelease", "6.8.0-50-generic\n")
	w("/etc/os-release", "NAME=\"Ubuntu\"\nPRETTY_NAME=\"Ubuntu 24.04.1 LTS\"\nID=ubuntu\nVERSION_ID=\"24.04\"\n")
	w("/etc/timezone", "Europe/Rome\n")
	w("/etc/default/locale", "LANG=en_US.UTF-8\n")
	w("/sys/block/sda/size", "2097152\n")
	w("/sys/block/sda/device/model", "QEMU HARDDISK   \n")
	w("/sys/block/sda/device/rev", "2.5+\n")
	w("/sys/block/sda/queue/rotational", "1\n")
	w("/sys/block/sda/removable", "0\n")
	w("/sys/block/sda/sda1/partition", "1\n")
	w("/sys/block/sda/sda1/size", "2095104\n")
	w("/sys/block/sda/sda1/dev", "8:1\n")
	w("/sys/block/loop0/size", "8\n")
	w("/run/udev/data/b8:1", "E:ID_FS_TYPE=ext4\n")
	w("/proc/self/mounts", "/dev/sda1 / ext4 rw,relatime 0 0\nproc /proc proc rw 0 0\n//nas/share /mnt/nas cifs rw,username=svc,password=MOUNTPWSECRET,vers=3.0 0 0\ntmpfs /run tmpfs rw,size=100k 0 0\n")
	w("/sys/bus/pci/devices/0000:00:03.0/vendor", "0x8086\n")
	w("/sys/bus/pci/devices/0000:00:03.0/device", "0x10d3\n")
	w("/sys/bus/pci/devices/0000:00:03.0/class", "0x020000\n")
	link("../../../bus/pci/drivers/e1000e", "/sys/bus/pci/devices/0000:00:03.0/driver")
	w("/sys/bus/pci/devices/0000:00:04.0/vendor", "0x1234\n")
	w("/sys/bus/pci/devices/0000:00:04.0/device", "0x1111\n")
	w("/sys/bus/pci/devices/0000:00:04.0/class", "0x030000\n")
	link("../../../module/e1000e", "/sys/bus/pci/drivers/e1000e/module")
	w("/sys/module/e1000e/version", "3.2.6-k\n")
	w("/sys/bus/usb/devices/1-1/idVendor", "0627\n")
	w("/sys/bus/usb/devices/1-1/idProduct", "0001\n")
	w("/sys/bus/usb/devices/1-1/bDeviceClass", "00\n")
	w("/sys/bus/usb/devices/1-1/product", "QEMU USB Tablet\n")
	w("/sys/bus/usb/devices/1-1/serial", "28754-0000\n")
	w("/sys/bus/usb/devices/1-1:1.0/bInterfaceClass", "03\n")
	w("/sys/bus/usb/drivers/usbhid/.keep", "")
	link("../../../bus/usb/drivers/usbhid", "/sys/bus/usb/devices/1-1:1.0/driver")
	w("/sys/class/dmi/id/sys_vendor", "QEMU\n")
	w("/sys/class/dmi/id/product_name", "Standard PC (Q35 + ICH9, 2009)\n")
	w("/sys/class/dmi/id/bios_vendor", "SeaBIOS\n")
	w("/sys/class/dmi/id/product_serial", "DMISERIAL\n")
	if err := os.Chmod(filepath.Join(root, "/sys/class/dmi/id/product_serial"), 0o000); err != nil {
		t.Fatal(err)
	}

	// Drivers.
	w("/proc/modules", "e1000e 286720 0 - Live 0x0000000000000000\nusbhid 77824 1 - Live 0x0000000000000000\n")

	// Configuration.
	w("/var/lib/dpkg/status", "Package: openssh-server\nStatus: install ok installed\nVersion: 1:9.6p1-3ubuntu13\nArchitecture: amd64\n\n"+
		"Package: removed-pkg\nStatus: deinstall ok config-files\nVersion: 1.0\nArchitecture: all\n\n"+
		"Package: bash\nStatus: install ok installed\nArchitecture: amd64\nVersion: 5.2.21-2ubuntu4\n")
	w("/etc/ufw/ufw.conf", "# comment\nENABLED=yes\nLOGLEVEL=low\n")
	w("/proc/sys/net/ipv4/ip_forward", "0\n")
	w("/proc/sys/kernel/randomize_va_space", "2\n")
	return root
}

func fakeRunner(t *testing.T) Runner {
	return func(_ context.Context, name string, args ...string) ([]byte, error) {
		cmd := name + " " + strings.Join(args, " ")
		switch {
		case strings.HasPrefix(cmd, "systemctl list-units --type=service"):
			return []byte("ssh.service loaded active running OpenBSD Secure Shell server\n● broken.service loaded failed failed Broken thing\n"), nil
		case strings.HasPrefix(cmd, "systemctl list-unit-files --type=service"):
			return []byte("ssh.service enabled enabled\nbroken.service enabled enabled\nidle.service enabled enabled\ngetty@.service enabled enabled\n"), nil
		case strings.HasPrefix(cmd, "systemctl list-units --type=timer"):
			return []byte("apt-daily.timer loaded active waiting Daily apt download activities\n"), nil
		case strings.HasPrefix(cmd, "systemctl show"):
			return []byte("Id=apt-daily.timer\nUnit=apt-daily.service\nActiveState=active\nNextElapseUSecRealtime=Thu 2026-12-10 06:00:00 UTC\nLastTriggerUSec=n/a\n"), nil
		case strings.HasPrefix(cmd, "systemctl list-units --state=failed"):
			return []byte("broken.service loaded failed failed Broken thing\n"), nil
		case strings.HasPrefix(cmd, "systemd-detect-virt"):
			return []byte("kvm\n"), nil
		}
		return nil, errors.New("unexpected command: " + cmd)
	}
}

func newFake(t *testing.T, root string, trace func(string)) *Collector {
	return &Collector{
		Root: root,
		Run:  fakeRunner(t),
		Addrs: func(name string) ([]string, error) {
			if name == "eth0" {
				return []string{"10.0.2.15/24", "fe80::5054:ff:fe12:3456/64"}, nil
			}
			return []string{"127.0.0.1/8", "::1/128"}, nil
		},
		Pending: func() (bool, uint32, uint32, bool) { return true, 7, 2, true },
		Now:     func() time.Time { return time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC) },
		Trace:   trace,
	}
}

func TestCollectFakeMachine(t *testing.T) {
	// As root the files the fake tree makes unreadable can be read: the checks
	// of what needs root are made only as another user.
	asRoot := os.Geteuid() == 0
	root := fakeRoot(t)
	snap := newFake(t, root, nil).Collect(context.Background(), TriggerRequest)

	if snap.GetInventoryVersion() != Version || snap.GetTrigger() != TriggerRequest || snap.GetFingerprint() == "" || snap.GetHeaderOnly() {
		t.Fatalf("header: %+v", snap)
	}
	n := snap.GetNetwork()
	if n.GetHostname() != "web1" || n.GetFqdn() != "web1.example.org" {
		t.Errorf("names: %q %q", n.GetHostname(), n.GetFqdn())
	}
	var eth *agentv1.InventoryInterface
	for _, i := range n.GetInterfaces() {
		if i.GetName() == "eth0" {
			eth = i
		}
		if i.GetName() == "lo" && i.GetKind() != "loopback" {
			t.Errorf("lo kind %q", i.GetKind())
		}
	}
	if eth == nil || eth.GetMac() != "52:54:00:12:34:56" || eth.GetMtu() != 1500 || eth.GetSpeedMbps() != 1000 || eth.GetDriver() != "e1000e" || eth.GetKind() != "ethernet" || len(eth.GetAddresses()) != 2 {
		t.Errorf("eth0: %+v", eth)
	}
	routes := map[string]string{}
	for _, r := range n.GetRoutes() {
		routes[r.GetFamily()+" "+r.GetDestination()] = r.GetGateway()
	}
	if routes["inet default"] != "10.0.2.1" || routes["inet6 default"] != "fe80::1" {
		t.Errorf("routes: %v", routes)
	}
	if _, ok := routes["inet 10.0.2.0/24"]; !ok {
		t.Errorf("routes: %v", routes)
	}
	if strings.Join(n.GetDnsServers(), ",") != "127.0.0.53,192.0.2.1,2001:db8::1" || strings.Join(n.GetDnsSearch(), ",") != "example.org,corp.example" {
		t.Errorf("dns: %v %v", n.GetDnsServers(), n.GetDnsSearch())
	}
	if len(n.GetListeners()) != 3 {
		t.Fatalf("listeners: %v", n.GetListeners())
	}
	l := map[uint32]*agentv1.InventoryListener{}
	for _, x := range n.GetListeners() {
		l[x.GetPort()] = x
	}
	if l[22].GetUser() != "root" || (!asRoot && l[22].GetProcess() != "") || l[22].GetAddress() != "0.0.0.0" {
		t.Errorf("ssh listener: %+v", l[22])
	}
	if l[8080].GetProcess() != "myapp" || l[8080].GetPid() != 4242 || l[8080].GetUser() != "alice" {
		t.Errorf("own listener: %+v", l[8080])
	}
	if l[53].GetProtocol() != "udp6" || l[53].GetAddress() != "::" {
		t.Errorf("udp6 listener: %+v", l[53])
	}

	hw := snap.GetHardware()
	if hw.GetCpuModel() != "Intel(R) Xeon(R) CPU" || hw.GetCpuThreads() != 2 || hw.GetCpuCores() != 2 || hw.GetCpuSockets() != 1 || hw.GetMemoryBytes() != 2048000*1024 || hw.GetSwapBytes() != 1024000*1024 {
		t.Errorf("cpu/mem: %+v", hw)
	}
	if hw.GetVirtualization() != "kvm" || hw.GetKernel() != "6.8.0-50-generic" || hw.GetOsName() != "Ubuntu 24.04.1 LTS" || hw.GetOsVersion() != "24.04" || hw.GetTimezone() != "Europe/Rome" || hw.GetLocale() != "en_US.UTF-8" || hw.GetBootTime().GetSeconds() != 1765000000 {
		t.Errorf("system: %+v", hw)
	}
	if hw.GetDmi()["sys_vendor"] != "QEMU" || (!asRoot && hw.GetDmi()["product_serial"] != "") {
		t.Errorf("dmi: %v", hw.GetDmi())
	}
	if len(hw.GetBlockDevices()) != 2 || hw.GetBlockDevices()[1].GetFilesystem() != "ext4" || hw.GetBlockDevices()[1].GetMountpoint() != "/" || hw.GetBlockDevices()[0].GetModel() != "QEMU HARDDISK" {
		t.Errorf("block devices: %v", hw.GetBlockDevices())
	}
	if len(hw.GetPci()) != 2 || hw.GetPci()[0].GetClassName() != "network" || hw.GetPci()[1].GetClassName() != "display" || hw.GetPci()[1].GetDriver() != "" {
		t.Errorf("pci: %v", hw.GetPci())
	}
	if len(hw.GetUsb()) != 1 || hw.GetUsb()[0].GetDriver() != "usbhid" || hw.GetUsb()[0].GetClassName() != "input" {
		t.Errorf("usb: %v", hw.GetUsb())
	}

	d := snap.GetDrivers()
	if len(d.GetModules()) != 2 || d.GetModules()[1].GetUsedBy() != 1 {
		t.Errorf("modules: %v", d.GetModules())
	}
	var withoutDriver, e1000 int
	for _, dev := range d.GetDevices() {
		if dev.GetDriver() == "" {
			withoutDriver++
		}
		if dev.GetDriver() == "e1000e" && dev.GetDriverVersion() == "3.2.6-k" {
			e1000++
		}
	}
	if withoutDriver != 1 || e1000 != 1 {
		t.Errorf("devices: %v", d.GetDevices())
	}

	u := snap.GetUsers()
	if len(u.GetUsers()) != 4 || u.GetSudoRulesState() != NoteNeedsGrant || len(u.GetSudoRules()) != 0 {
		t.Fatalf("users: %v", u)
	}
	alice := u.GetUsers()[2]
	if alice.GetName() != "alice" || alice.GetSystem() || alice.GetLocked() != "unknown" || alice.GetLastLoginFrom() != "192.0.2.50" || alice.GetLastLogin() == nil {
		t.Errorf("alice: %+v", alice)
	}
	if strings.Join(alice.GetGroups(), ",") != "alice,sudo,docker" {
		t.Errorf("alice groups: %v", alice.GetGroups())
	}
	if !u.GetUsers()[1].GetSystem() || !u.GetUsers()[1].GetNoLoginShell() {
		t.Errorf("daemon: %+v", u.GetUsers()[1])
	}
	for _, g := range u.GetGroups() {
		if g.GetName() == "docker" && (g.GetPrivilege() != "docker" || len(g.GetMembers()) != 2) {
			t.Errorf("docker group: %+v", g)
		}
		if g.GetName() == "alice" && g.GetPrivilege() != "" {
			t.Errorf("alice group: %+v", g)
		}
	}

	cfg := snap.GetConfig()
	if cfg.GetPackageManager() != "dpkg" || cfg.GetPackagesTotal() != 2 || cfg.GetPackages()[0].GetName() != "bash" || cfg.GetPackages()[1].GetVersion() != "1:9.6p1-3ubuntu13" {
		t.Errorf("packages: %v", cfg.GetPackages())
	}
	if !cfg.GetPendingReported() || cfg.GetPendingUpdates() != 7 || cfg.GetPendingSecurity() != 2 || !cfg.GetRebootRequired() {
		t.Errorf("pending: %+v", cfg)
	}
	svc := map[string]*agentv1.InventoryService{}
	for _, s := range cfg.GetServices() {
		svc[s.GetName()] = s
	}
	if svc["broken.service"].GetActive() != "failed" || svc["ssh.service"].GetEnabled() != "enabled" || svc["idle.service"].GetActive() != "inactive" || svc["getty@.service"] != nil {
		t.Errorf("services: %v", cfg.GetServices())
	}
	if len(cfg.GetTimers()) != 1 || cfg.GetTimers()[0].GetUnit() != "apt-daily.service" || cfg.GetTimers()[0].GetNext() == nil || cfg.GetTimers()[0].GetLast() != nil {
		t.Errorf("timers: %v", cfg.GetTimers())
	}
	progs := []string{}
	for _, j := range cfg.GetCron() {
		progs = append(progs, j.GetUser()+":"+j.GetProgram())
	}
	if strings.Join(progs, " ") != "root:cd alice:/usr/local/bin/push root:/usr/bin/curl root:/etc/cron.daily/logrotate" {
		t.Errorf("cron: %v", progs)
	}
	if cfg.GetFirewall().GetTool() != "ufw" || cfg.GetFirewall().GetState() != "active" || cfg.GetFirewall().GetRulesState() != NoteNeedsGrant {
		t.Errorf("firewall: %v", cfg.GetFirewall())
	}
	if cfg.GetSshd()["PasswordAuthentication"] != "no" || cfg.GetSshd()["PermitRootLogin"] != "prohibit-password" || cfg.GetSshd()["Port"] != "2222" || cfg.GetSshd()["X11Forwarding"] != "" || len(cfg.GetSshd()) != 3 {
		t.Errorf("sshd: %v", cfg.GetSshd())
	}
	if len(cfg.GetMounts()) != 3 {
		t.Errorf("mounts: %v", cfg.GetMounts())
	}
	if cfg.GetSysctl()["net.ipv4.ip_forward"] != "0" || cfg.GetSysctl()["kernel.randomize_va_space"] != "2" {
		t.Errorf("sysctl: %v", cfg.GetSysctl())
	}

	states := map[string]string{}
	notes := map[string]bool{}
	for _, s := range snap.GetSections() {
		states[s.GetName()] = s.GetState()
		for _, n := range s.GetNotes() {
			notes[s.GetName()+"/"+n.GetCode()+"/"+n.GetSubject()] = true
		}
	}
	if len(states) != 5 {
		t.Errorf("sections: %v", states)
	}
	want := []string{"users/needs_grant/sudo_rules", "users/needs_root/account_lock", "config/needs_grant/firewall_rules", "config/not_supported/sshd_match"}
	if !asRoot {
		want = append(want, "hardware/needs_root/dmi_serial", "network/needs_root/listening_owner")
	}
	for _, want := range want {
		if !notes[want] {
			t.Errorf("missing note %s in %v", want, notes)
		}
	}
	if proto.Size(snap) > DefaultMaxBytes {
		t.Errorf("snapshot of %d bytes", proto.Size(snap))
	}
}

// TestNeverCollected proves the "never collected" list of #62 on a fake
// machine that has every one of those things: none of them is opened, and
// none of their values is in the snapshot.
func TestNeverCollected(t *testing.T) {
	root := fakeRoot(t)
	var opened []string
	c := newFake(t, root, func(p string) { opened = append(opened, p) })
	snap := c.Collect(context.Background(), TriggerRequest)
	header := c.Header(context.Background())

	for _, p := range opened {
		base := filepath.Base(p)
		switch {
		case strings.HasPrefix(p, "/etc/shadow"), strings.HasPrefix(p, "/etc/gshadow"),
			strings.HasPrefix(p, "/etc/sudoers"),
			strings.HasSuffix(base, "_key"), strings.Contains(p, "/.ssh/"),
			strings.HasSuffix(base, "history"),
			strings.HasSuffix(p, "/environ"), strings.HasSuffix(p, "/cmdline"),
			strings.HasPrefix(p, "/home/"), strings.HasPrefix(p, "/root"):
			t.Errorf("the collector opened %s", p)
		}
	}
	out := protojson.Format(snap) + protojson.Format(header)
	for _, secret := range []string{
		"PASSWDHASHSECRET", "GROUPPWSECRET", "SHADOWHASHSECRET", "GSHADOWSECRET", "SUDOERSSECRET", "SUDOERSDSECRET",
		"HOSTKEYSECRET", "USERKEYSECRET", "PRIVATE KEY", "HISTORYSECRET", "ENVIRONSECRET", "CMDLINESECRET",
		"CRONENVSECRET", "CRONARGSECRET", "MOUNTPWSECRET", "Alice Person", "--token", "Bearer", "$6$",
	} {
		if strings.Contains(out, secret) {
			t.Errorf("the snapshot contains %q", secret)
		}
	}
}

func TestFingerprintFollowsChanges(t *testing.T) {
	root := fakeRoot(t)
	c := newFake(t, root, nil)
	ctx := context.Background()
	a := c.Fingerprint(ctx)
	if a != c.Fingerprint(ctx) {
		t.Fatal("the fingerprint is not stable")
	}
	// A new account changes it.
	f, err := os.OpenFile(filepath.Join(root, "/etc/passwd"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("carol:x:1002:1002::/home/carol:/bin/bash\n")
	_ = f.Close()
	b := c.Fingerprint(ctx)
	if a == b {
		t.Fatal("a new account does not change the fingerprint")
	}
	// A new listening port changes it.
	tcp := filepath.Join(root, "/proc/net/tcp")
	content, _ := os.ReadFile(tcp)
	content = append(content, []byte("   3: 00000000:0050 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 555 1\n")...)
	if err := os.WriteFile(tcp, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if b == c.Fingerprint(ctx) {
		t.Fatal("a new listening port does not change the fingerprint")
	}
}

// A section that cannot be read is a note, never a failed snapshot.
func TestEmptyMachineIsPartial(t *testing.T) {
	c := &Collector{Root: t.TempDir(), Now: time.Now}
	snap := c.Collect(context.Background(), TriggerStart)
	if len(snap.GetSections()) != 5 {
		t.Fatalf("sections: %v", snap.GetSections())
	}
	for _, s := range snap.GetSections() {
		if s.GetState() == "ok" && s.GetName() != SectionDrivers {
			t.Errorf("section %s is ok on an empty machine: %v", s.GetName(), s.GetNotes())
		}
	}
	if snap.GetUsers().GetSudoRulesState() != NoteNeedsGrant {
		t.Error("the sudo rules state is missing")
	}
}

func TestFitCutsToTheLimit(t *testing.T) {
	root := fakeRoot(t)
	var b strings.Builder
	for i := 0; i < 5000; i++ {
		b.WriteString("Package: pkg-number-" + strings.Repeat("x", 20) + string(rune('a'+i%26)) + "\nStatus: install ok installed\nVersion: 1.0." + strings.Repeat("9", 10) + "\nArchitecture: amd64\n\n")
	}
	if err := os.WriteFile(filepath.Join(root, "/var/lib/dpkg/status"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	c := newFake(t, root, nil)
	c.MaxBytes = 64 << 10
	snap := c.Collect(context.Background(), TriggerRequest)
	if proto.Size(snap) > 64<<10 {
		t.Fatalf("snapshot of %d bytes", proto.Size(snap))
	}
	if !snap.GetTruncated() || snap.GetConfig().GetPackagesTotal() != 5000 || len(snap.GetConfig().GetPackages()) >= 5000 {
		t.Fatalf("truncated %v, total %d, listed %d", snap.GetTruncated(), snap.GetConfig().GetPackagesTotal(), len(snap.GetConfig().GetPackages()))
	}
	found := false
	for _, s := range snap.GetSections() {
		for _, n := range s.GetNotes() {
			if n.GetCode() == NoteTruncated && n.GetSubject() == "packages" {
				found = true
			}
		}
	}
	if !found {
		t.Error("no truncated note for the packages")
	}
}

func TestSafeOptionsAndCronProgram(t *testing.T) {
	if got := safeOptions("rw,username=svc,password=x,credentials=/etc/c,vers=3.0"); got != "rw,username=<hidden>,password=<hidden>,credentials=<hidden>,vers=3.0" {
		t.Errorf("safeOptions: %s", got)
	}
	for in, want := range map[string]string{
		"/usr/bin/foo --x y":   "/usr/bin/foo",
		"FOO=bar /bin/run arg": "/bin/run",
		"$(cat secret)":        "",
		"":                     "",
	} {
		if got := cronProgram(strings.Fields(in)); got != want {
			t.Errorf("cronProgram(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestThisMachine collects the machine the test runs on: it must not fail,
// must fit, and must say what it could not read.
func TestThisMachine(t *testing.T) {
	if _, err := os.Stat("/proc/self/mounts"); err != nil {
		t.Skip("no /proc")
	}
	snap := New().Collect(context.Background(), TriggerRequest)
	if proto.Size(snap) > DefaultMaxBytes || len(snap.GetSections()) != 5 || snap.GetHardware().GetKernel() == "" {
		t.Fatalf("size %d, sections %v", proto.Size(snap), snap.GetSections())
	}
	t.Logf("%d bytes in %d ms; %d packages, %d services, %d listeners, %d users", proto.Size(snap), snap.GetDurationMs(),
		snap.GetConfig().GetPackagesTotal(), len(snap.GetConfig().GetServices()), len(snap.GetNetwork().GetListeners()), len(snap.GetUsers().GetUsers()))
}
