package inventory

import (
	"context"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/netip"
	"sort"
	"strconv"
	"strings"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

const (
	maxInterfaces = 256
	maxRoutes     = 512
	maxListeners  = 512
	// maxProcScan bounds the processes looked at to find who owns a socket.
	maxProcScan = 8192
)

func (c *Collector) network(ctx context.Context, s *section, pw passwdDB) *agentv1.InventoryNetwork {
	out := &agentv1.InventoryNetwork{Hostname: cut(c.read("/proc/sys/kernel/hostname"))}
	if out.Hostname == "" {
		out.Hostname = cut(c.read("/etc/hostname"))
	}
	out.Fqdn = c.fqdnFromHosts(out.Hostname)
	if out.Fqdn == "" && c.FQDN != nil {
		out.Fqdn = cut(c.FQDN(ctx, out.Hostname))
	}
	out.Interfaces = c.interfaces(s)
	out.Routes = c.routes(s)
	out.DnsServers, out.DnsSearch = c.dns(s)
	out.Listeners = c.listeners(s, pw)
	return out
}

// fqdnFromHosts finds the host's full name in /etc/hosts: the first name of
// a line that also names the host and has a domain.
func (c *Collector) fqdnFromHosts(hostname string) string {
	if hostname == "" {
		return ""
	}
	if strings.Contains(hostname, ".") {
		return hostname
	}
	content, _ := c.readFile("/etc/hosts")
	for _, line := range strings.Split(content, "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		if len(f) < 2 || !contains(f[1:], hostname) {
			continue
		}
		for _, n := range f[1:] {
			if strings.HasPrefix(n, hostname+".") {
				return cut(n)
			}
		}
	}
	return ""
}

func (c *Collector) interfaces(s *section) []*agentv1.InventoryInterface {
	entries, err := c.readDir("/sys/class/net")
	if err != nil {
		s.fileErr("interfaces", "/sys/class/net", err)
		return nil
	}
	var out []*agentv1.InventoryInterface
	for _, e := range entries {
		if len(out) >= maxInterfaces {
			s.note(NoteTruncated, "interfaces", strconv.Itoa(len(entries)))
			break
		}
		name := e.Name()
		base := "/sys/class/net/" + name
		ifc := &agentv1.InventoryInterface{
			Name:   cut(name),
			State:  cut(c.read(base + "/operstate")),
			Mac:    cut(c.read(base + "/address")),
			Driver: cut(c.readlinkBase(base + "/device/driver")),
		}
		if v, err := strconv.ParseUint(c.read(base+"/mtu"), 10, 32); err == nil {
			ifc.Mtu = uint32(v)
		}
		// A link that is down answers EINVAL or -1: no speed.
		if v, err := strconv.ParseInt(c.read(base+"/speed"), 10, 64); err == nil && v > 0 && v < 1<<31 {
			ifc.SpeedMbps = uint32(v)
		}
		ifc.Kind = c.interfaceKind(base, name)
		if c.Addrs != nil {
			addrs, err := c.Addrs(name)
			if err != nil {
				s.note(NoteCommandFailed, "addresses", name)
			}
			for _, a := range addrs {
				ifc.Addresses = append(ifc.Addresses, cut(a))
			}
		}
		out = append(out, ifc)
	}
	return out
}

func (c *Collector) interfaceKind(base, name string) string {
	typ := c.read(base + "/type")
	switch {
	case typ == "772" || name == "lo":
		return "loopback"
	case c.exists(base + "/wireless"):
		return "wireless"
	case c.exists(base + "/bridge"):
		return "bridge"
	case c.exists(base + "/bonding"):
		return "bond"
	case strings.Contains(c.read(base+"/uevent"), "DEVTYPE=vlan"):
		return "vlan"
	case !c.exists(base + "/device"):
		return "virtual"
	case typ == "1":
		return "ethernet"
	}
	return "other"
}

// routes reads the kernel's routing tables, IPv4 and IPv6.
func (c *Collector) routes(s *section) []*agentv1.InventoryRoute {
	var out []*agentv1.InventoryRoute
	content, err := c.readFile("/proc/net/route")
	if err != nil {
		s.fileErr("routes", "/proc/net/route", err)
	}
	for i, line := range strings.Split(content, "\n") {
		f := strings.Fields(line)
		if i == 0 || len(f) < 8 {
			continue
		}
		flags, _ := strconv.ParseUint(f[3], 16, 32)
		if flags&1 == 0 { // not up
			continue
		}
		dst, ok1 := hexIPv4(f[1])
		gw, ok2 := hexIPv4(f[2])
		mask, ok3 := hexIPv4(f[7])
		if !ok1 || !ok2 || !ok3 {
			continue
		}
		bits := maskBits(mask)
		r := &agentv1.InventoryRoute{Interface: cut(f[0]), Family: "inet"}
		if bits == 0 && dst.IsUnspecified() {
			r.Destination = "default"
		} else {
			r.Destination = netip.PrefixFrom(dst, bits).String()
		}
		if !gw.IsUnspecified() {
			r.Gateway = gw.String()
		}
		if m, err := strconv.ParseUint(f[6], 10, 32); err == nil {
			r.Metric = uint32(m)
		}
		out = append(out, r)
	}
	content6, err := c.readFile("/proc/net/ipv6_route")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.fileErr("routes", "/proc/net/ipv6_route", err)
	}
	for _, line := range strings.Split(content6, "\n") {
		f := strings.Fields(line)
		if len(f) < 10 || f[9] == "lo" {
			continue
		}
		flags, _ := strconv.ParseUint(f[8], 16, 32)
		if flags&1 == 0 || flags&0x80000000 != 0 { // not up, or a local route
			continue
		}
		dst, ok1 := hexIPv6(f[0])
		plen, err1 := strconv.ParseUint(f[1], 16, 8)
		gw, ok2 := hexIPv6(f[4])
		if !ok1 || !ok2 || err1 != nil || dst.IsMulticast() {
			continue
		}
		r := &agentv1.InventoryRoute{Interface: cut(f[9]), Family: "inet6"}
		if plen == 0 && dst.IsUnspecified() {
			r.Destination = "default"
		} else {
			r.Destination = netip.PrefixFrom(dst, int(plen)).String()
		}
		if !gw.IsUnspecified() {
			r.Gateway = gw.String()
		}
		if m, err := strconv.ParseUint(f[5], 16, 32); err == nil {
			r.Metric = uint32(m)
		}
		out = append(out, r)
	}
	if len(out) > maxRoutes {
		s.note(NoteTruncated, "routes", strconv.Itoa(len(out)))
		out = out[:maxRoutes]
	}
	return out
}

// hexIPv4 decodes an address of /proc/net/route or /proc/net/tcp: eight hex
// digits in the machine's (little-endian) order.
func hexIPv4(h string) (netip.Addr, bool) {
	b, err := hex.DecodeString(h)
	if err != nil || len(b) != 4 {
		return netip.Addr{}, false
	}
	return netip.AddrFrom4([4]byte{b[3], b[2], b[1], b[0]}), true
}

// hexIPv6 decodes 32 hex digits: in /proc/net/ipv6_route they are in network
// order.
func hexIPv6(h string) (netip.Addr, bool) {
	b, err := hex.DecodeString(h)
	if err != nil || len(b) != 16 {
		return netip.Addr{}, false
	}
	return netip.AddrFrom16([16]byte(b)), true
}

// hexIPv6Sock decodes the address of /proc/net/tcp6: four 32-bit words, each
// in the machine's (little-endian) order.
func hexIPv6Sock(h string) (netip.Addr, bool) {
	b, err := hex.DecodeString(h)
	if err != nil || len(b) != 16 {
		return netip.Addr{}, false
	}
	var a [16]byte
	for w := 0; w < 4; w++ {
		for i := 0; i < 4; i++ {
			a[w*4+i] = b[w*4+3-i]
		}
	}
	return netip.AddrFrom16(a).Unmap(), true
}

func maskBits(m netip.Addr) int {
	b := m.As4()
	n := 0
	for _, x := range b {
		for x&0x80 != 0 {
			n++
			x <<= 1
		}
	}
	return n
}

// dns reads the name servers and the search domains of /etc/resolv.conf;
// behind systemd-resolved's stub, the servers it forwards to as well.
func (c *Collector) dns(s *section) (servers, search []string) {
	parse := func(p string) ([]string, []string, error) {
		content, err := c.readFile(p)
		var sv, se []string
		for _, line := range strings.Split(content, "\n") {
			f := strings.Fields(line)
			if len(f) < 2 {
				continue
			}
			switch f[0] {
			case "nameserver":
				sv = append(sv, cut(f[1]))
			case "search", "domain":
				for _, d := range f[1:] {
					se = append(se, cut(d))
				}
			}
		}
		return sv, se, err
	}
	servers, search, err := parse("/etc/resolv.conf")
	if err != nil {
		s.fileErr("dns", "/etc/resolv.conf", err)
	}
	if contains(servers, "127.0.0.53") {
		if up, upSearch, err := parse("/run/systemd/resolve/resolv.conf"); err == nil {
			for _, x := range up {
				if !contains(servers, x) {
					servers = append(servers, x)
				}
			}
			for _, x := range upSearch {
				if !contains(search, x) {
					search = append(search, x)
				}
			}
		}
	}
	if len(servers) > 16 {
		servers = servers[:16]
	}
	if len(search) > 16 {
		search = search[:16]
	}
	return servers, search
}

// socket is one listening socket of /proc/net.
type socket struct {
	proto string
	addr  netip.Addr
	port  uint16
	uid   uint32
	inode string
}

// readListeners lists the listening TCP sockets and the bound UDP sockets.
func (c *Collector) readListeners(s *section) []socket {
	var out []socket
	for _, p := range []string{"tcp", "tcp6", "udp", "udp6"} {
		content, err := c.readFile("/proc/net/" + p)
		if err != nil {
			if s != nil && !errors.Is(err, fs.ErrNotExist) {
				s.fileErr("listeners", "/proc/net/"+p, err)
			}
			continue
		}
		v6 := strings.HasSuffix(p, "6")
		for i, line := range strings.Split(content, "\n") {
			f := strings.Fields(line)
			if i == 0 || len(f) < 10 {
				continue
			}
			// TCP: LISTEN (0A). UDP: unconnected (07) with no remote end.
			if (p[0] == 't' && f[3] != "0A") || (p[0] == 'u' && (f[3] != "07" || !strings.HasSuffix(f[2], ":0000"))) {
				continue
			}
			host, port, ok := strings.Cut(f[1], ":")
			if !ok {
				continue
			}
			var addr netip.Addr
			if v6 {
				addr, ok = hexIPv6Sock(host)
			} else {
				addr, ok = hexIPv4(host)
			}
			pn, err := strconv.ParseUint(port, 16, 16)
			uid, err2 := strconv.ParseUint(f[7], 10, 32)
			if !ok || err != nil || err2 != nil {
				continue
			}
			out = append(out, socket{proto: p, addr: addr, port: uint16(pn), uid: uint32(uid), inode: f[9]})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].port != out[j].port {
			return out[i].port < out[j].port
		}
		return out[i].proto < out[j].proto
	})
	return out
}

func (c *Collector) listeners(s *section, pw passwdDB) []*agentv1.InventoryListener {
	socks := c.readListeners(s)
	if len(socks) > maxListeners {
		s.note(NoteTruncated, "listeners", strconv.Itoa(len(socks)))
		socks = socks[:maxListeners]
	}
	owners, unreadable := c.socketOwners(socks)
	var out []*agentv1.InventoryListener
	missing := 0
	for _, k := range socks {
		l := &agentv1.InventoryListener{Protocol: k.proto, Address: k.addr.String(), Port: uint32(k.port)}
		if name, ok := pw.byUID[k.uid]; ok {
			l.User = name
		} else {
			l.User = strconv.FormatUint(uint64(k.uid), 10)
		}
		if o, ok := owners[k.inode]; ok {
			l.Pid, l.Process = o.pid, o.name
		} else {
			missing++
		}
		out = append(out, l)
	}
	if missing > 0 && unreadable {
		// The sockets of other users' processes: their open files are readable
		// only by root.
		s.note(NoteNeedsRoot, "listening_owner", strconv.Itoa(missing))
	}
	return out
}

type owner struct {
	pid  uint32
	name string
}

// socketOwners finds which process holds each socket, by its inode, in the
// open files of the processes the agent may look into (its own user's). It
// reads the links of /proc/<pid>/fd and the name in /proc/<pid>/comm, never a
// command line or an environment.
func (c *Collector) socketOwners(socks []socket) (map[string]owner, bool) {
	out := map[string]owner{}
	if len(socks) == 0 {
		return out, false
	}
	want := map[string]bool{}
	for _, k := range socks {
		want["socket:["+k.inode+"]"] = true
	}
	procs, err := c.readDir("/proc")
	if err != nil {
		return out, true
	}
	unreadable := false
	seen := 0
	for _, p := range procs {
		pid, err := strconv.ParseUint(p.Name(), 10, 32)
		if err != nil {
			continue
		}
		if seen++; seen > maxProcScan {
			break
		}
		fds, err := c.readDir("/proc/" + p.Name() + "/fd")
		if err != nil {
			unreadable = true
			continue
		}
		for _, fd := range fds {
			t := c.readlink("/proc/" + p.Name() + "/fd/" + fd.Name())
			if want[t] {
				inode := strings.TrimSuffix(strings.TrimPrefix(t, "socket:["), "]")
				if _, ok := out[inode]; !ok {
					out[inode] = owner{pid: uint32(pid), name: cut(c.read("/proc/" + p.Name() + "/comm"))}
				}
			}
		}
		if len(out) == len(want) {
			break
		}
	}
	return out, unreadable
}
