package inventory

import (
	"bufio"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/CodexCircle/Regulus/internal/roothelper"
)

// Named root-helper operations for inventory reads that require elevated
// privileges (#951, ARCH-3, ARCH-4). Every operation returns metadata or
// machine facts only, never secret or user content (SEC-13).
const (
	OpSudoSummary         = "inventory.sudo_summary"
	OpUserCrontabsSummary = "inventory.user_crontabs_summary"
	OpFirewallSummary     = "inventory.firewall_summary"
	OpAccountLocks        = "inventory.account_locks"
	OpDMISerials          = "inventory.dmi_serials"
	OpSocketOwners        = "inventory.socket_owners"
)

// HelperConfig configures the privileged inventory operations on the unified
// root helper (#951).
type HelperConfig struct {
	// Root is the filesystem root to read (default "/"). Tests set a temp dir.
	Root string
	// Allowed reports whether the node's local opt-in permits privileged
	// inventory reads (SEC-2). Nil or returning false refuses every read.
	Allowed func() bool
	// Run executes a fixed system command (e.g. nft, ufw, iptables). Nil uses
	// exec.CommandContext.
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)
}

// SudoSummary reports presence and counts of sudoers rules without rule text.
type SudoSummary struct {
	Present bool `json:"present"`
	Files   int  `json:"files"`
	Rules   int  `json:"rules"`
}

// CrontabsSummary reports presence and counts of user crontabs without content.
type CrontabsSummary struct {
	Present bool `json:"present"`
	Users   int  `json:"users"`
	Jobs    int  `json:"jobs"`
}

// FirewallSummary reports presence and count of firewall rules without rule text.
type FirewallSummary struct {
	Present bool   `json:"present"`
	Tool    string `json:"tool,omitempty"`
	Rules   int    `json:"rules"`
}

// DMISerials reports hardware serial numbers from sysfs DMI.
type DMISerials struct {
	ProductSerial string `json:"product_serial,omitempty"`
	BoardSerial   string `json:"board_serial,omitempty"`
}

// SocketOwner maps a listening socket inode to its owning process metadata.
type SocketOwner struct {
	Inode string `json:"inode"`
	PID   int    `json:"pid"`
	Comm  string `json:"comm"`
	UID   uint32 `json:"uid"`
}

// RegisterHelperOps registers the closed set of LevelRead inventory operations
// on srv (#951, ARCH-3, ARCH-4).
func RegisterHelperOps(srv *roothelper.Server, cfg HelperConfig) {
	if cfg.Root == "" {
		cfg.Root = "/"
	}
	if cfg.Run == nil {
		cfg.Run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, name, args...).Output()
		}
	}
	guard := func(fn func(context.Context) roothelper.Response) roothelper.HandlerFunc {
		return func(ctx context.Context, _ roothelper.Request) roothelper.Response {
			if cfg.Allowed == nil || !cfg.Allowed() {
				return roothelper.ErrorResponse(roothelper.CodeRefused, "privileged inventory reads are not allowed on this node")
			}
			return fn(ctx)
		}
	}

	srv.Register(roothelper.OpSpec{
		Name:  OpSudoSummary,
		Level: roothelper.LevelRead,
		Handler: guard(func(context.Context) roothelper.Response {
			return roothelper.OKResponse(readSudoSummary(cfg.Root))
		}),
	})
	srv.Register(roothelper.OpSpec{
		Name:  OpUserCrontabsSummary,
		Level: roothelper.LevelRead,
		Handler: guard(func(context.Context) roothelper.Response {
			return roothelper.OKResponse(readUserCrontabsSummary(cfg.Root))
		}),
	})
	srv.Register(roothelper.OpSpec{
		Name:  OpFirewallSummary,
		Level: roothelper.LevelRead,
		Handler: guard(func(ctx context.Context) roothelper.Response {
			return roothelper.OKResponse(readFirewallSummary(ctx, cfg.Root, cfg.Run))
		}),
	})
	srv.Register(roothelper.OpSpec{
		Name:  OpAccountLocks,
		Level: roothelper.LevelRead,
		Handler: guard(func(context.Context) roothelper.Response {
			locks, err := readAccountLocks(cfg.Root)
			if err != nil {
				return roothelper.ErrorResponse(roothelper.CodeOperationFailed, err.Error())
			}
			return roothelper.OKResponse(locks)
		}),
	})
	srv.Register(roothelper.OpSpec{
		Name:  OpDMISerials,
		Level: roothelper.LevelRead,
		Handler: guard(func(context.Context) roothelper.Response {
			return roothelper.OKResponse(readDMISerials(cfg.Root))
		}),
	})
	srv.Register(roothelper.OpSpec{
		Name:  OpSocketOwners,
		Level: roothelper.LevelRead,
		Handler: guard(func(context.Context) roothelper.Response {
			return roothelper.OKResponse(readSocketOwners(cfg.Root))
		}),
	})
}

func hostPath(root, p string) string {
	return filepath.Join(root, strings.TrimPrefix(p, "/"))
}

func countNonCommentLines(path string) (int, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	count := 0
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		count++
	}
	return count, true
}

func readSudoSummary(root string) SudoSummary {
	var out SudoSummary
	if n, ok := countNonCommentLines(hostPath(root, "/etc/sudoers")); ok {
		out.Present = true
		out.Files++
		out.Rules += n
	}
	dir := hostPath(root, "/etc/sudoers.d")
	entries, err := os.ReadDir(dir)
	if err == nil {
		out.Present = true
		for _, e := range entries {
			if e.IsDir() || strings.HasPrefix(e.Name(), ".") || strings.HasSuffix(e.Name(), "~") {
				continue
			}
			if n, ok := countNonCommentLines(filepath.Join(dir, e.Name())); ok {
				out.Files++
				out.Rules += n
			}
		}
	}
	return out
}

func readUserCrontabsSummary(root string) CrontabsSummary {
	var out CrontabsSummary
	dir := hostPath(root, "/var/spool/cron/crontabs")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	out.Present = true
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if n, ok := countNonCommentLines(filepath.Join(dir, e.Name())); ok {
			out.Users++
			out.Jobs += n
		}
	}
	return out
}

func readFirewallSummary(ctx context.Context, root string, run func(context.Context, string, ...string) ([]byte, error)) FirewallSummary {
	// Check ufw first if configured, then nft, then iptables.
	if b, err := os.ReadFile(hostPath(root, "/etc/ufw/ufw.conf")); err == nil && strings.Contains(strings.ToUpper(string(b)), "ENABLED=YES") {
		if out, err := run(ctx, "ufw", "status"); err == nil {
			rules := 0
			pastHeader := false
			sc := bufio.NewScanner(strings.NewReader(string(out)))
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if strings.HasPrefix(line, "--") {
					pastHeader = true
					continue
				}
				if pastHeader && line != "" {
					rules++
				}
			}
			return FirewallSummary{Present: true, Tool: "ufw", Rules: rules}
		}
	}
	if out, err := run(ctx, "nft", "list", "ruleset"); err == nil {
		rules := 0
		sc := bufio.NewScanner(strings.NewReader(string(out)))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "table ") && !strings.HasPrefix(line, "chain ") && line != "{" && line != "}" && !strings.HasPrefix(line, "type ") && !strings.HasPrefix(line, "policy ") {
				rules++
			}
		}
		return FirewallSummary{Present: true, Tool: "nftables", Rules: rules}
	}
	if out, err := run(ctx, "iptables", "-S"); err == nil {
		rules := 0
		sc := bufio.NewScanner(strings.NewReader(string(out)))
		for sc.Scan() {
			if strings.HasPrefix(strings.TrimSpace(sc.Text()), "-A ") {
				rules++
			}
		}
		return FirewallSummary{Present: true, Tool: "iptables", Rules: rules}
	}
	return FirewallSummary{}
}

func readAccountLocks(root string) (map[string]bool, error) {
	b, err := os.ReadFile(hostPath(root, "/etc/shadow"))
	if err != nil {
		return nil, err
	}
	locks := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() && len(locks) < maxUsers {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, ":", 3)
		if len(parts) < 2 || parts[0] == "" {
			continue
		}
		pw := parts[1]
		locks[parts[0]] = pw == "" || strings.HasPrefix(pw, "!") || strings.HasPrefix(pw, "*")
	}
	return locks, nil
}

func readDMISerials(root string) DMISerials {
	readTrim := func(p string) string {
		b, err := os.ReadFile(hostPath(root, p))
		if err != nil {
			return ""
		}
		s := strings.TrimSpace(string(b))
		if len(s) > 256 {
			s = s[:256]
		}
		return s
	}
	return DMISerials{
		ProductSerial: readTrim("/sys/class/dmi/id/product_serial"),
		BoardSerial:   readTrim("/sys/class/dmi/id/board_serial"),
	}
}

func readSocketOwners(root string) []SocketOwner {
	procDir := hostPath(root, "/proc")
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return nil
	}
	var out []SocketOwner
	scanned := 0
	for _, e := range entries {
		if !e.IsDir() || scanned >= maxProcScan {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		scanned++
		fdDir := filepath.Join(procDir, e.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		comm := strings.TrimSpace(readSmall(filepath.Join(procDir, e.Name(), "comm")))
		var uid uint32
		if fi, err := os.Stat(filepath.Join(procDir, e.Name())); err == nil {
			if st, ok := fi.Sys().(*syscall.Stat_t); ok {
				uid = st.Uid
			}
		}
		for _, fd := range fds {
			if fd.Type()&fs.ModeSymlink == 0 {
				continue
			}
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil || !strings.HasPrefix(target, "socket:[") || !strings.HasSuffix(target, "]") {
				continue
			}
			inode := strings.TrimSuffix(strings.TrimPrefix(target, "socket:["), "]")
			out = append(out, SocketOwner{Inode: inode, PID: pid, Comm: comm, UID: uid})
			if len(out) >= 2048 {
				return out
			}
		}
	}
	return out
}

func readSmall(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}
