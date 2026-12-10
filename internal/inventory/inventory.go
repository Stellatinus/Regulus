package inventory

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// Version is InventorySnapshot.inventory_version of what this package fills.
const Version = 1

// The section names, as sent in InventorySnapshot.sections.
const (
	SectionNetwork  = "network"
	SectionHardware = "hardware"
	SectionDrivers  = "drivers"
	SectionUsers    = "users"
	SectionConfig   = "config"
)

// The note codes (InventoryNote.code). The dashboard has a text for each.
const (
	NoteNotFound         = "not_found"
	NotePermissionDenied = "permission_denied"
	NoteNeedsRoot        = "needs_root"
	NoteNeedsGrant       = "needs_grant"
	NoteCommandFailed    = "command_failed"
	NoteTimeout          = "timeout"
	NoteTruncated        = "truncated"
	NoteNotSupported     = "not_supported"
)

// The triggers (InventorySnapshot.trigger).
const (
	TriggerRequest = "request"
	TriggerChange  = "change"
	TriggerStart   = "start"
)

const (
	// DefaultMaxBytes is how large a snapshot may be: below the agent port's
	// limit of 256 KiB per message (internal/hub/limits.go), with room for the
	// envelope.
	DefaultMaxBytes = 224 << 10
	// maxFileBytes bounds one file read whole (the package database is read
	// line by line and is not bound by it).
	maxFileBytes = 1 << 20
	// commandTimeout bounds one command.
	commandTimeout = 10 * time.Second
	// maxString bounds one text field.
	maxString = 256
)

// Runner runs a read-only command and returns what it printed.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Collector reads the inventory. The zero value is not usable: use New.
type Collector struct {
	// Root is the root of the file system, "/" except in tests.
	Root string
	// Run runs the read-only commands (systemctl, rpm, systemd-detect-virt).
	Run Runner
	// Addrs lists the addresses of an interface, with their prefix. The
	// default asks the kernel (net.Interface.Addrs).
	Addrs func(name string) ([]string, error)
	// FQDN returns the fully qualified name of the host, or "".
	FQDN func(ctx context.Context, hostname string) string
	// Pending gives what the agent knows about pending updates (its reading
	// of the apt state); nil, or reported false, means it knows nothing.
	Pending func() (reported bool, updates, security uint32, reboot bool)
	// Container is the container the agent runs in (SystemInfo.container).
	Container string
	// Now is the clock.
	Now func() time.Time
	// MaxBytes is the largest snapshot; DefaultMaxBytes when zero.
	MaxBytes int
	// Trace, when set, is told every path the collector opens, lists or
	// follows. Tests use it to prove what is never read.
	Trace func(path string)
}

// New returns a collector of this machine.
func New() *Collector {
	return &Collector{
		Root:  "/",
		Run:   execRunner,
		Addrs: kernelAddrs,
		FQDN:  lookupFQDN,
		Now:   time.Now,
	}
}

// execRunner runs a command with a timeout, without a shell, in the C locale.
func execRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, path, args...) //nolint:gosec // a fixed list of read-only commands
	cmd.Env = []string{"LANG=C", "LC_ALL=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin", "SYSTEMD_PAGER=", "SYSTEMD_COLORS=0"}
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	return out, err
}

func kernelAddrs(name string) ([]string, error) {
	ifc, err := net.InterfaceByName(name)
	if err != nil {
		return nil, err
	}
	addrs, err := ifc.Addrs()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a.String())
	}
	return out, nil
}

func lookupFQDN(ctx context.Context, hostname string) string {
	if hostname == "" || strings.Contains(hostname, ".") {
		return hostname
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cname, err := net.DefaultResolver.LookupCNAME(ctx, hostname)
	if err != nil {
		return ""
	}
	cname = strings.TrimSuffix(cname, ".")
	if !strings.HasPrefix(cname, hostname+".") {
		return ""
	}
	return cname
}

// path is p (an absolute path of the machine) under Root.
func (c *Collector) path(p string) string {
	if c.Root == "" || c.Root == "/" {
		return p
	}
	return filepath.Join(c.Root, p)
}

func (c *Collector) trace(p string) {
	if c.Trace != nil {
		c.Trace(p)
	}
}

// open opens a file of the machine for reading.
func (c *Collector) open(p string) (*os.File, error) {
	c.trace(p)
	return os.Open(c.path(p))
}

// readFile reads a file of the machine, at most maxFileBytes.
func (c *Collector) readFile(p string) (string, error) {
	f, err := c.open(p)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxFileBytes))
	return string(b), err
}

// read is readFile without the error, trimmed.
func (c *Collector) read(p string) string {
	s, _ := c.readFile(p)
	return strings.TrimSpace(s)
}

func (c *Collector) readDir(p string) ([]os.DirEntry, error) {
	c.trace(p)
	return os.ReadDir(c.path(p))
}

// readlinkBase is the last element of where a symbolic link points.
func (c *Collector) readlinkBase(p string) string {
	c.trace(p)
	t, err := os.Readlink(c.path(p))
	if err != nil {
		return ""
	}
	return filepath.Base(t)
}

func (c *Collector) readlink(p string) string {
	c.trace(p)
	t, _ := os.Readlink(c.path(p))
	return t
}

func (c *Collector) stat(p string) (os.FileInfo, error) {
	c.trace(p)
	return os.Stat(c.path(p))
}

func (c *Collector) exists(p string) bool {
	_, err := c.stat(p)
	return err == nil
}

func (c *Collector) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Collector) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if c.Run == nil {
		return nil, exec.ErrNotFound
	}
	return c.Run(ctx, name, args...)
}

// lines calls fn for each line of a file of the machine, without a bound on
// the size (the package database).
func (c *Collector) lines(p string, fn func(line string)) error {
	f, err := c.open(p)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		fn(sc.Text())
	}
	return sc.Err()
}

// section collects the notes of one section.
type section struct {
	name        string
	notes       []*agentv1.InventoryNote
	unavailable bool
}

func (s *section) note(code, subject, detail string) {
	for _, n := range s.notes {
		if n.Code == code && n.Subject == subject {
			return
		}
	}
	if len(s.notes) < 32 {
		s.notes = append(s.notes, &agentv1.InventoryNote{Code: code, Subject: subject, Detail: cut(detail)})
	}
}

// fileErr turns the error of reading a file into a note.
func (s *section) fileErr(subject, path string, err error) {
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		s.note(NoteNotFound, subject, path)
	case errors.Is(err, fs.ErrPermission):
		s.note(NotePermissionDenied, subject, path)
	default:
		s.note(NoteCommandFailed, subject, path)
	}
}

// cmdErr turns the error of a command into a note.
func (s *section) cmdErr(subject, command string, err error) {
	switch {
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		s.note(NoteNotFound, subject, command)
	case errors.Is(err, context.DeadlineExceeded):
		s.note(NoteTimeout, subject, command)
	default:
		s.note(NoteCommandFailed, subject, command)
	}
}

func (s *section) result() *agentv1.InventorySection {
	state := "ok"
	switch {
	case s.unavailable:
		state = "unavailable"
	case len(s.notes) > 0:
		state = "partial"
		// A note that only says what needs root or a grant is not a failure
		// to read what the agent may read.
		all := true
		for _, n := range s.notes {
			if n.Code != NoteNeedsRoot && n.Code != NoteNeedsGrant {
				all = false
			}
		}
		if all {
			state = "ok"
		}
	}
	return &agentv1.InventorySection{Name: s.name, State: state, Notes: s.notes}
}

// cut bounds a text field.
func cut(s string) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= maxString {
		return s
	}
	s = s[:maxString]
	for len(s) > 0 && !isRuneStart(s[len(s)-1]) {
		s = s[:len(s)-1]
	}
	return s
}

func isRuneStart(b byte) bool { return b < 0x80 || b >= 0xC0 }

// Collect reads the whole inventory. It never fails: what cannot be read is
// a note in its section. trigger is one of the Trigger constants.
func (c *Collector) Collect(ctx context.Context, trigger string) *agentv1.InventorySnapshot {
	began := c.now()
	snap := &agentv1.InventorySnapshot{
		InventoryVersion: Version,
		CollectedAt:      timestamppb.New(began),
		Trigger:          trigger,
	}
	passwd := c.readPasswd()

	ns := &section{name: SectionNetwork}
	snap.Network = c.network(ctx, ns, passwd)
	hw := &section{name: SectionHardware}
	snap.Hardware = c.hardware(ctx, hw)
	drv := &section{name: SectionDrivers}
	snap.Drivers = c.drivers(drv, snap.Hardware)
	usr := &section{name: SectionUsers}
	snap.Users = c.users(usr, passwd)
	cfg := &section{name: SectionConfig}
	snap.Config = c.config(ctx, cfg)

	secs := []*section{ns, hw, drv, usr, cfg}
	c.fit(snap, secs)
	for _, s := range secs {
		snap.Sections = append(snap.Sections, s.result())
	}
	snap.Fingerprint = c.Fingerprint(ctx)
	d := c.now().Sub(began)
	snap.DurationMs = uint32(min(max(d.Milliseconds(), 0), 1<<31)) //nolint:gosec // bounded above
	return snap
}

// Header is the snapshot sent after a connection: the version and the
// fingerprint only.
func (c *Collector) Header(ctx context.Context) *agentv1.InventorySnapshot {
	return &agentv1.InventorySnapshot{
		InventoryVersion: Version,
		CollectedAt:      timestamppb.New(c.now()),
		HeaderOnly:       true,
		Fingerprint:      c.Fingerprint(ctx),
	}
}

// fit cuts the longest lists until the snapshot is at most MaxBytes, and
// notes in each section what was cut.
func (c *Collector) fit(snap *agentv1.InventorySnapshot, secs []*section) {
	limit := c.MaxBytes
	if limit <= 0 {
		limit = DefaultMaxBytes
	}
	// The room the section notes take is added after this, so keep a margin.
	limit -= 4 << 10
	type trimmer struct {
		sec     *section
		subject string
		n       func() int
		keep    func(int)
	}
	byName := map[string]*section{}
	for _, s := range secs {
		byName[s.name] = s
	}
	cfg, hw, drv, usr, nw := snap.Config, snap.Hardware, snap.Drivers, snap.Users, snap.Network
	trimmers := []trimmer{
		{byName[SectionConfig], "packages", func() int { return len(cfg.Packages) }, func(k int) { cfg.Packages = cfg.Packages[:k] }},
		{byName[SectionDrivers], "modules", func() int { return len(drv.Modules) }, func(k int) { drv.Modules = drv.Modules[:k] }},
		{byName[SectionConfig], "services", func() int { return len(cfg.Services) }, func(k int) { cfg.Services = cfg.Services[:k] }},
		{byName[SectionHardware], "cpu_flags", func() int { return len(hw.CpuFlags) }, func(k int) { hw.CpuFlags = hw.CpuFlags[:k] }},
		{byName[SectionConfig], "cron", func() int { return len(cfg.Cron) }, func(k int) { cfg.Cron = cfg.Cron[:k] }},
		{byName[SectionConfig], "timers", func() int { return len(cfg.Timers) }, func(k int) { cfg.Timers = cfg.Timers[:k] }},
		{byName[SectionConfig], "mounts", func() int { return len(cfg.Mounts) }, func(k int) { cfg.Mounts = cfg.Mounts[:k] }},
		{byName[SectionNetwork], "listeners", func() int { return len(nw.Listeners) }, func(k int) { nw.Listeners = nw.Listeners[:k] }},
		{byName[SectionNetwork], "routes", func() int { return len(nw.Routes) }, func(k int) { nw.Routes = nw.Routes[:k] }},
		{byName[SectionDrivers], "devices", func() int { return len(drv.Devices) }, func(k int) { drv.Devices = drv.Devices[:k] }},
		{byName[SectionHardware], "usb", func() int { return len(hw.Usb) }, func(k int) { hw.Usb = hw.Usb[:k] }},
		{byName[SectionHardware], "pci", func() int { return len(hw.Pci) }, func(k int) { hw.Pci = hw.Pci[:k] }},
		{byName[SectionUsers], "groups", func() int { return len(usr.Groups) }, func(k int) { usr.Groups = usr.Groups[:k] }},
		{byName[SectionUsers], "users", func() int { return len(usr.Users) }, func(k int) { usr.Users = usr.Users[:k] }},
		{byName[SectionHardware], "block_devices", func() int { return len(hw.BlockDevices) }, func(k int) { hw.BlockDevices = hw.BlockDevices[:k] }},
		{byName[SectionNetwork], "interfaces", func() int { return len(nw.Interfaces) }, func(k int) { nw.Interfaces = nw.Interfaces[:k] }},
	}
	for proto.Size(snap) > limit {
		// Halve the list that is the longest now.
		best := -1
		for i, t := range trimmers {
			if t.n() > 0 && (best < 0 || t.n() > trimmers[best].n()) {
				best = i
			}
		}
		if best < 0 {
			return
		}
		t := trimmers[best]
		t.keep(t.n() / 2)
		t.sec.note(NoteTruncated, t.subject, "")
		snap.Truncated = true
	}
}
