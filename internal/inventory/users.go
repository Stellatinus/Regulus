package inventory

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// passwdEntry is one line of /etc/passwd without its password field, which is
// never kept (on an old system it can hold the hash itself).
type passwdEntry struct {
	name  string
	uid   uint32
	gid   uint32
	home  string
	shell string
}

type passwdDB struct {
	entries []passwdEntry
	byUID   map[uint32]string
	err     error
}

func (c *Collector) readPasswd() passwdDB {
	db := passwdDB{byUID: map[uint32]string{}}
	content, err := c.readFile("/etc/passwd")
	if err != nil {
		db.err = err
		return db
	}
	for _, line := range strings.Split(content, "\n") {
		f := strings.Split(line, ":")
		if len(f) < 7 || f[0] == "" || strings.HasPrefix(f[0], "#") || strings.HasPrefix(f[0], "+") || strings.HasPrefix(f[0], "-") {
			continue
		}
		uid, err1 := strconv.ParseUint(f[2], 10, 32)
		gid, err2 := strconv.ParseUint(f[3], 10, 32)
		if err1 != nil || err2 != nil {
			continue
		}
		// f[1] (the password field) and f[4] (the comment, a person's name) are
		// not kept.
		e := passwdEntry{name: cut(f[0]), uid: uint32(uid), gid: uint32(gid), home: cut(f[5]), shell: cut(f[6])}
		db.entries = append(db.entries, e)
		if _, ok := db.byUID[e.uid]; !ok {
			db.byUID[e.uid] = e.name
		}
	}
	return db
}

// privilegedGroups are the groups that give power over the machine.
var privilegedGroups = map[string]bool{
	"sudo": true, "wheel": true, "admin": true, "docker": true, "lxd": true,
	"libvirt": true, "adm": true, "systemd-journal": true, "root": true,
}

// lastlogRecord is the size of one record of /var/log/lastlog on Linux
// (glibc's struct lastlog: a 32-bit time, a 32-byte line, a 256-byte host).
const lastlogRecord = 4 + 32 + 256

// maxUsers and maxGroups bound the lists.
const (
	maxUsers  = 2000
	maxGroups = 2000
)

func (c *Collector) users(s *section, pw passwdDB) *agentv1.InventoryUsers {
	out := &agentv1.InventoryUsers{SudoRulesState: NoteNeedsGrant}
	// The rules are in /etc/sudoers and /etc/sudoers.d, which only root reads;
	// they are never opened here.
	s.note(NoteNeedsGrant, "sudo_rules", "/etc/sudoers")
	// Whether an account is locked is in /etc/shadow, never read.
	s.note(NoteNeedsRoot, "account_lock", "/etc/shadow")
	if pw.err != nil {
		s.fileErr("passwd", "/etc/passwd", pw.err)
		s.unavailable = true
		return out
	}
	uidMin := c.uidMin()

	type group struct {
		name    string
		gid     uint32
		members []string
	}
	var groups []*group
	byGID := map[uint32]*group{}
	content, err := c.readFile("/etc/group")
	if err != nil {
		s.fileErr("groups", "/etc/group", err)
	}
	for _, line := range strings.Split(content, "\n") {
		f := strings.Split(line, ":")
		if len(f) < 4 || f[0] == "" || strings.HasPrefix(f[0], "#") {
			continue
		}
		gid, err := strconv.ParseUint(f[2], 10, 32)
		if err != nil {
			continue
		}
		// f[1], the group password field, is not kept.
		g := &group{name: cut(f[0]), gid: uint32(gid)}
		for _, m := range strings.Split(f[3], ",") {
			if m = strings.TrimSpace(m); m != "" {
				g.members = append(g.members, cut(m))
			}
		}
		groups = append(groups, g)
		if _, ok := byGID[g.gid]; !ok {
			byGID[g.gid] = g
		}
	}

	last, lastErr := c.openLastlog()
	if last != nil {
		defer func() { _ = last.close() }()
	} else if lastErr != nil && !errors.Is(lastErr, fs.ErrNotExist) {
		s.fileErr("last_login", "/var/log/lastlog", lastErr)
	}
	ll2, ll2Err := c.readLastlog2()
	if ll2Err != nil && !errors.Is(ll2Err, fs.ErrNotExist) {
		s.fileErr("last_login", "/var/lib/lastlog/lastlog2.db", ll2Err)
	}
	wtmp, wtmpErr := c.readWtmpdb()
	if wtmpErr != nil && !errors.Is(wtmpErr, fs.ErrNotExist) {
		s.fileErr("last_login", "/var/lib/wtmpdb/wtmp.db", wtmpErr)
	}

	for _, e := range pw.entries {
		if len(out.Users) >= maxUsers {
			s.note(NoteTruncated, "users", strconv.Itoa(len(pw.entries)))
			break
		}
		u := &agentv1.InventoryUser{
			Name: e.name, Uid: e.uid, Gid: e.gid, Home: e.home, Shell: e.shell,
			System:       e.uid != 0 && e.uid < uidMin,
			NoLoginShell: noLogin(e.shell),
			Locked:       "unknown",
		}
		if pg := byGID[e.gid]; pg != nil {
			u.Groups = append(u.Groups, pg.name)
			if !contains(pg.members, e.name) {
				pg.members = append(pg.members, e.name)
			}
		}
		for _, g := range groups {
			if g.gid != e.gid && contains(g.members, e.name) {
				u.Groups = append(u.Groups, g.name)
			}
		}
		if last != nil {
			if at, from, ok := last.read(e.uid); ok {
				u.LastLogin = timestamppb.New(at)
				u.LastLoginFrom = from
			}
		}
		if u.LastLogin == nil {
			if rec, ok := ll2[e.name]; ok {
				u.LastLogin = timestamppb.New(rec.at)
				u.LastLoginFrom = rec.from
			} else if rec, ok := wtmp[e.name]; ok {
				u.LastLogin = timestamppb.New(rec.at)
				u.LastLoginFrom = rec.from
			}
		}
		out.Users = append(out.Users, u)
	}
	for _, g := range groups {
		if len(out.Groups) >= maxGroups {
			s.note(NoteTruncated, "groups", strconv.Itoa(len(groups)))
			break
		}
		ig := &agentv1.InventoryGroup{Name: g.name, Gid: g.gid, Members: g.members}
		if privilegedGroups[g.name] {
			ig.Privilege = g.name
		}
		out.Groups = append(out.Groups, ig)
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func noLogin(shell string) bool {
	base := shell[strings.LastIndex(shell, "/")+1:]
	return base == "nologin" || base == "false" || shell == ""
}

// uidMin is UID_MIN of /etc/login.defs (1000 when it does not say); only that
// line is looked at.
func (c *Collector) uidMin() uint32 {
	content, _ := c.readFile("/etc/login.defs")
	for _, line := range strings.Split(content, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "UID_MIN" {
			if n, err := strconv.ParseUint(f[1], 10, 32); err == nil {
				return uint32(n)
			}
		}
	}
	return 1000
}

type lastlog struct {
	f interface {
		ReadAt(p []byte, off int64) (int, error)
		Close() error
	}
}

func (c *Collector) openLastlog() (*lastlog, error) {
	f, err := c.open("/var/log/lastlog")
	if err != nil {
		return nil, err
	}
	return &lastlog{f: f}, nil
}

func (l *lastlog) close() error { return l.f.Close() }

// read returns the last login of uid, if there was one.
func (l *lastlog) read(uid uint32) (time.Time, string, bool) {
	buf := make([]byte, lastlogRecord)
	n, err := l.f.ReadAt(buf, int64(uid)*lastlogRecord)
	if n < lastlogRecord && err != nil {
		return time.Time{}, "", false
	}
	sec := binary.LittleEndian.Uint32(buf[:4])
	if sec == 0 {
		return time.Time{}, "", false
	}
	host := strings.TrimRight(string(buf[36:]), "\x00")
	if i := strings.IndexByte(host, 0); i >= 0 {
		host = host[:i]
	}
	return time.Unix(int64(sec), 0).UTC(), cut(host), true
}
