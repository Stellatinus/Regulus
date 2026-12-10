package nodeaccess

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Options of Enable, Disable and Status.
type Options struct {
	// NoSudo leaves the account without sudo (Enable) and removes the sudoers
	// file of an earlier run.
	NoSudo bool
	// Rotate makes a new key pair even when access is already on.
	Rotate bool
	// Purge (Disable) deletes the account and its home instead of locking it.
	Purge bool
	// AgentDataDir is the data directory of the agent (or of the hub, for its
	// built-in agent), where the handoff file goes.
	AgentDataDir string
	// AgentUser owns the handoff file; default "regulus".
	AgentUser string
}

// Result says what a call changed, one line each, and what went wrong without
// stopping it.
type Result struct {
	Changes  []string
	Warnings []string
	// KeyHandedOff is true when a new key pair was made and its private half
	// waits in the handoff file.
	KeyHandedOff bool
}

// undo collects the steps that put things back when Enable fails.
type undo []func()

func (u *undo) add(f func()) { *u = append(*u, f) }

func (u undo) rollback() {
	for i := len(u) - 1; i >= 0; i-- {
		u[i]()
	}
}

// writeFile writes a file atomically with exactly this mode (whatever the
// umask), and registers how to put the previous state back.
func writeFile(abs string, data []byte, mode os.FileMode, u *undo) error {
	prev, rerr := os.ReadFile(abs)
	var prevMode os.FileMode
	existed := rerr == nil
	if existed {
		if st, err := os.Stat(abs); err == nil {
			prevMode = st.Mode().Perm()
		}
	} else if !errors.Is(rerr, fs.ErrNotExist) {
		return rerr
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	tmp := abs + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, abs); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	u.add(func() {
		if existed {
			_ = os.WriteFile(abs, prev, prevMode)
			_ = os.Chmod(abs, prevMode)
		} else {
			_ = os.Remove(abs)
		}
	})
	return nil
}

// removeFile deletes a file and registers how to bring it back. It reports
// whether there was one.
func removeFile(abs string, u *undo) (bool, error) {
	prev, err := os.ReadFile(abs)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(abs); err == nil {
		mode = st.Mode().Perm()
	}
	if err := os.Remove(abs); err != nil {
		return false, err
	}
	if u != nil {
		u.add(func() { _ = os.WriteFile(abs, prev, mode); _ = os.Chmod(abs, mode) })
	}
	return true, nil
}

func fileIs(abs string, want string) bool {
	data, err := os.ReadFile(abs)
	return err == nil && string(data) == want
}

var sshdBinaries = []string{"/usr/sbin/sshd", "/usr/local/sbin/sshd", "/sbin/sshd", "/usr/bin/sshd"}

// sshdBinary finds the sshd executable.
func sshdBinary(h Host) (string, bool) {
	for _, b := range sshdBinaries {
		if st, err := os.Stat(p(h, b)); err == nil && !st.IsDir() {
			return b, true
		}
	}
	if b, err := h.LookPath("sshd"); err == nil {
		return b, true
	}
	return "", false
}

// sshdState says which sshd units run. reload is the service to reload, ""
// when only a socket is active (sshd starts with the next connection and reads
// the configuration then).
func sshdState(ctx context.Context, h Host) (running bool, reload string) {
	active := func(unit string) bool {
		_, err := h.Run(ctx, "systemctl", "is-active", "--quiet", unit)
		return err == nil
	}
	for _, u := range []string{"ssh", "sshd"} {
		if active(u) {
			return true, u
		}
	}
	for _, u := range []string{"ssh.socket", "sshd.socket"} {
		if active(u) {
			return true, ""
		}
	}
	return false, ""
}

// checkSshdConfig refuses what would make the account unable to log in or the
// drop-in useless, and says why. Nothing has been changed when it fails.
func checkSshdConfig(h Host) error {
	root := strings.TrimSuffix(h.Path("/"), "/")
	main := p(h, SshdConfigPath)
	data, err := os.ReadFile(main)
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", SshdConfigPath, err)
	}
	included := false
	for _, d := range globalDirectives(main) {
		if d.key == "include" {
			for _, a := range d.args {
				if strings.Contains(a, "sshd_config.d") {
					included = true
				}
			}
		}
	}
	if !included {
		// Include may also come after a Match line; accept it anywhere.
		for _, line := range strings.Split(string(data), "\n") {
			f := strings.Fields(line)
			if len(f) >= 2 && strings.EqualFold(f[0], "include") && strings.Contains(line, "sshd_config.d") && !strings.HasPrefix(strings.TrimSpace(line), "#") {
				included = true
			}
		}
	}
	if !included {
		return fmt.Errorf("%s does not include %s/*.conf, so the drop-in that lets %s log in would be ignored. Add the line \"Include %s/*.conf\" at the top of %s and run this again. Nothing was changed", SshdConfigPath, SshdConfigDir, Username, SshdConfigDir, SshdConfigPath)
	}

	var allowUsers, allowGroups, denyUsers, denyGroups []string
	for _, f := range sshdConfigFiles(root, path.Base(DropInPath)) {
		for _, d := range globalDirectives(f) {
			switch d.key {
			case "allowusers":
				allowUsers = append(allowUsers, d.args...)
			case "allowgroups":
				allowGroups = append(allowGroups, d.args...)
			case "denyusers":
				denyUsers = append(denyUsers, d.args...)
			case "denygroups":
				denyGroups = append(denyGroups, d.args...)
			}
		}
	}
	if len(allowUsers) > 0 && !matchList(allowUsers, Username, true) {
		return fmt.Errorf("sshd is set to accept only some users (AllowUsers %s) and %s is not one of them, so it could never log in. Add %s to AllowUsers in your sshd configuration, or remove the line, and run this again. Nothing was changed", strings.Join(allowUsers, " "), Username, Username)
	}
	if len(allowGroups) > 0 && !matchList(allowGroups, Username, false) {
		return fmt.Errorf("sshd is set to accept only some groups (AllowGroups %s) and the group %s is not one of them, so the account could never log in. Add the group %s to AllowGroups in your sshd configuration, or remove the line, and run this again. Nothing was changed", strings.Join(allowGroups, " "), Username, Username)
	}
	if matchList(denyUsers, Username, true) {
		return fmt.Errorf("sshd refuses %s (DenyUsers %s), so it could never log in. Remove it from DenyUsers and run this again. Nothing was changed", Username, strings.Join(denyUsers, " "))
	}
	if matchList(denyGroups, Username, false) {
		return fmt.Errorf("sshd refuses the group %s (DenyGroups %s), so the account could never log in. Remove it from DenyGroups and run this again. Nothing was changed", Username, strings.Join(denyGroups, " "))
	}
	return nil
}

// matchList reports whether name matches a pattern list of sshd (wildcards,
// "!" to exclude). With users set, "user@host" patterns count by their user.
func matchList(patterns []string, name string, users bool) bool {
	matched := false
	for _, pat := range patterns {
		neg := strings.HasPrefix(pat, "!")
		pat = strings.TrimPrefix(pat, "!")
		if users {
			if i := strings.IndexByte(pat, '@'); i > 0 {
				pat = pat[:i]
			}
		}
		if ok, _ := path.Match(pat, name); ok {
			if neg {
				return false
			}
			matched = true
		}
	}
	return matched
}

// hostKey returns the node's sshd host public key as "type base64".
func hostKey(h Host) (string, error) {
	for _, t := range []string{"ed25519", "ecdsa", "rsa"} {
		data, err := os.ReadFile(p(h, "/etc/ssh/ssh_host_"+t+"_key.pub"))
		if err != nil {
			continue
		}
		if f := strings.Fields(string(data)); len(f) >= 2 {
			return f[0] + " " + f[1], nil
		}
	}
	return "", errors.New("no sshd host key found in /etc/ssh (ssh_host_ed25519_key.pub, ssh_host_ecdsa_key.pub or ssh_host_rsa_key.pub): the hub pins it, so it has to exist. Start sshd once or run ssh-keygen -A, then try again")
}

func userExists(ctx context.Context, h Host) bool {
	_, err := h.Run(ctx, "id", "-u", Username)
	return err == nil
}

// sudoMode is what to do with the sudoers file.
type sudoMode int

const (
	sudoCreate sudoMode = iota // write it
	sudoKeep                   // rewrite it only if it is there (host-sync)
	sudoRemove                 // delete it
)

// applyConfig writes the sshd drop-in and the sudoers file as wanted, and
// returns what changed. Nothing is validated here.
func applyConfig(ctx context.Context, h Host, mode sudoMode, u *undo) (changes []string, err error) {
	if !fileIs(p(h, DropInPath), dropInContent) {
		if err := writeFile(p(h, DropInPath), []byte(dropInContent), 0o644, u); err != nil {
			return changes, err
		}
		changes = append(changes, "wrote "+DropInPath)
	}
	sudoers := p(h, SudoersPath)
	switch mode {
	case sudoRemove:
		if ok, err := removeFile(sudoers, u); err != nil {
			return changes, err
		} else if ok {
			changes = append(changes, "removed "+SudoersPath)
		}
	case sudoKeep, sudoCreate:
		if mode == sudoKeep {
			if _, err := os.Stat(sudoers); err != nil {
				break
			}
		}
		if fileIs(sudoers, sudoersContent) {
			break
		}
		// sudo ignores a file whose name has a dot, so the check can read the
		// candidate before it takes the place of the real one.
		candAbs := SudoersPath + ".check"
		cand := p(h, candAbs)
		if err := os.MkdirAll(filepath.Dir(cand), 0o755); err != nil {
			return changes, err
		}
		if err := os.WriteFile(cand, []byte(sudoersContent), 0o440); err != nil {
			return changes, err
		}
		cerr := run(ctx, h, "visudo", "-cf", candAbs)
		_ = os.Remove(cand)
		if cerr != nil {
			return changes, fmt.Errorf("the sudoers file did not pass visudo: %w", cerr)
		}
		if err := writeFile(sudoers, []byte(sudoersContent), 0o440, u); err != nil {
			return changes, err
		}
		changes = append(changes, "wrote "+SudoersPath)
	}
	return changes, nil
}

// validateAndReload checks sshd's configuration and reloads it.
func validateAndReload(ctx context.Context, h Host, sshd, reload string) error {
	if err := run(ctx, h, sshd, "-t"); err != nil {
		return fmt.Errorf("sshd does not accept the new configuration: %w", err)
	}
	if reload != "" {
		if err := run(ctx, h, "systemctl", "reload", reload); err != nil {
			return fmt.Errorf("sshd could not reload: %w", err)
		}
	}
	return nil
}

// ErrNotRoot is returned by Enable and Disable when the process is not root.
var ErrNotRoot = errors.New("this changes users, sshd and sudo, so it needs root: run it with sudo")

// Enable turns SSH access on (see the package comment). When it is already on
// it keeps the key and the handoff, and only restores what is missing, unless
// opts.Rotate asks for a new key pair. When it returns an error nothing was
// changed: every step is undone.
func Enable(ctx context.Context, h Host, opts Options) (Result, error) {
	var res Result
	if h.Euid() != 0 {
		return res, ErrNotRoot
	}
	if err := checkPlatform(h); err != nil {
		return res, err
	}
	opts = withDefaults(opts)
	if st, err := os.Stat(p(h, opts.AgentDataDir)); err != nil || !st.IsDir() {
		return res, fmt.Errorf("the agent's data directory %s does not exist, so there is nowhere to hand the key over. Is the agent (or the hub) installed on this machine? Use --agent-data-dir if it is somewhere else", opts.AgentDataDir)
	}
	sshd, ok := sshdBinary(h)
	if !ok {
		return res, errors.New("sshd is not installed on this machine, so there is nothing for the terminal to log in to. Install the OpenSSH server (for example: apt install openssh-server), then try again. Nothing was changed")
	}
	running, reload := sshdState(ctx, h)
	if !running {
		return res, errors.New("sshd is installed but not running. Start it (for example: systemctl enable --now ssh), then try again. Nothing was changed")
	}
	if err := checkSshdConfig(h); err != nil {
		return res, err
	}
	hk, err := hostKey(h)
	if err != nil {
		return res, err
	}
	akPath := p(h, AuthorizedKeysPath)
	already := AccessEnabled(akPath)
	newKey := !already || opts.Rotate

	var tx undo
	fail := func(err error) (Result, error) {
		tx.rollback()
		// The configuration is back as it was; make a running sshd read it.
		if reload != "" {
			_ = run(ctx, h, "systemctl", "reload", reload)
		}
		return Result{}, err
	}

	// The account.
	if !userExists(ctx, h) {
		if err := run(ctx, h, "useradd", "--system", "--create-home", "--home-dir", HomeDir, "--shell", "/bin/bash", "--user-group", Username); err != nil {
			return fail(fmt.Errorf("cannot create the user %s: %w", Username, err))
		}
		tx.add(func() { _ = run(ctx, h, "userdel", "--remove", Username) })
		res.Changes = append(res.Changes, "created the user "+Username)
	}
	// A password of "*" never matches, and unlike a locked account it lets sshd
	// accept a key. This also undoes a lock left by an earlier Disable.
	if err := run(ctx, h, "usermod", "--password", "*", "--shell", "/bin/bash", Username); err != nil {
		return fail(fmt.Errorf("cannot set up the user %s: %w", Username, err))
	}

	// sshd reads the key as the account, so the directories above it must be
	// searchable by it.
	if err := ensureSearchable(p(h, "/etc/regulus"), &tx); err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(p(h, KeyDir), 0o755); err != nil {
		return fail(err)
	}
	if err := os.Chmod(p(h, KeyDir), 0o755); err != nil {
		return fail(err)
	}

	var handoff *Handoff
	if newKey {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return fail(err)
		}
		sshPub, err := ssh.NewPublicKey(pub)
		if err != nil {
			return fail(err)
		}
		block, err := ssh.MarshalPrivateKey(priv, Username)
		if err != nil {
			return fail(err)
		}
		pubLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub)))
		if err := writeFile(akPath, []byte(authorizedKeyPrefix+pubLine+" "+Username+"\n"), 0o644, &tx); err != nil {
			return fail(err)
		}
		handoff = &Handoff{
			Username:   Username,
			PublicKey:  pubLine,
			PrivateKey: string(pem.EncodeToMemory(block)),
			HostKey:    hk,
			Port:       SSHPort(strings.TrimSuffix(h.Path("/"), "/")),
		}
		res.Changes = append(res.Changes, "wrote the public key to "+AuthorizedKeysPath)
	}

	mode := sudoCreate
	if opts.NoSudo {
		mode = sudoRemove
	}
	changes, err := applyConfig(ctx, h, mode, &tx)
	res.Changes = append(res.Changes, changes...)
	if err != nil {
		return fail(err)
	}
	if err := validateAndReload(ctx, h, sshd, reload); err != nil {
		return fail(err)
	}

	// Prove the key works before the private half leaves this machine: a
	// drop-in that sshd ignores, or a Match block earlier in the file, would
	// otherwise be found only when an administrator opens a terminal.
	if handoff != nil {
		root := strings.TrimSuffix(h.Path("/"), "/")
		addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(SSHPort(root)))
		if err := h.SelfTest(ctx, addr, []byte(handoff.PrivateKey), handoff.HostKey); err != nil {
			return fail(fmt.Errorf("the key was written, but a test login as %s at %s failed (%w), so everything was put back. Check that sshd reads %s (no earlier Match block, no AllowUsers/DenyUsers that excludes %s) and run this again", Username, addr, err, DropInPath, Username))
		}
		res.Changes = append(res.Changes, "tested a real login as "+Username)
	}

	if handoff != nil {
		if err := writeHandoff(h, opts, *handoff); err != nil {
			return fail(err)
		}
		res.KeyHandedOff = true
		res.Changes = append(res.Changes, "left the private key for the agent in "+filepath.Join(opts.AgentDataDir, HandoffFile)+" (the agent sends it to the hub and deletes it)")
	}
	if len(res.Changes) == 0 {
		res.Changes = append(res.Changes, "nothing to do: SSH access was already on")
	}
	return res, nil
}

func withDefaults(o Options) Options {
	if o.AgentUser == "" {
		o.AgentUser = DefaultAgentUser
	}
	return o
}

// ensureSearchable adds the "others may search" bit to a directory, so the
// account can reach the key beneath it. It never removes a permission.
func ensureSearchable(dir string, u *undo) error {
	st, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		u.add(func() { _ = os.Remove(dir) })
		return nil
	}
	if err != nil {
		return err
	}
	perm := st.Mode().Perm()
	if perm&0o001 != 0 {
		return nil
	}
	if err := os.Chmod(dir, perm|0o001); err != nil {
		return err
	}
	u.add(func() { _ = os.Chmod(dir, perm) })
	return nil
}

// writeHandoff leaves the handoff file: mode 0600, the agent's user as owner,
// put in place only when complete.
func writeHandoff(h Host, o Options, hf Handoff) error {
	data, err := json.Marshal(hf)
	if err != nil {
		return err
	}
	dst := filepath.Join(p(h, o.AgentDataDir), HandoffFile)
	tmp := filepath.Join(p(h, o.AgentDataDir), "."+HandoffFile+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	cleanup := func(err error) error { _ = os.Remove(tmp); return err }
	if err := os.Chmod(tmp, 0o600); err != nil {
		return cleanup(err)
	}
	if err := h.Chown(tmp, o.AgentUser); err != nil {
		return cleanup(fmt.Errorf("cannot give the handoff file to %s: %w", o.AgentUser, err))
	}
	if err := os.Rename(tmp, dst); err != nil {
		return cleanup(err)
	}
	return nil
}

// Disable turns SSH access off: it removes the authorized key, the sshd
// drop-in, the sudoers file and any handoff file, locks the account (or
// deletes it with opts.Purge) and reloads sshd. It is safe to run when access
// is already off, and it does not need sshd to be present.
func Disable(ctx context.Context, h Host, opts Options) (Result, error) {
	var res Result
	if h.Euid() != 0 {
		return res, ErrNotRoot
	}
	opts = withDefaults(opts)
	var errs []error
	removed := func(abs, what string) {
		ok, err := removeFile(p(h, abs), nil)
		switch {
		case err != nil:
			errs = append(errs, err)
		case ok:
			res.Changes = append(res.Changes, "removed "+what)
		}
	}
	removed(AuthorizedKeysPath, AuthorizedKeysPath)
	_ = os.Remove(p(h, KeyDir)) // only when empty
	removed(DropInPath, DropInPath)
	removed(SudoersPath, SudoersPath)
	if opts.AgentDataDir != "" {
		removed(filepath.Join(opts.AgentDataDir, HandoffFile), "the handoff file")
	}

	if userExists(ctx, h) {
		// End what is open: a session of the account must not outlive the key.
		_, _ = h.Run(ctx, "pkill", "-KILL", "-u", Username)
		if opts.Purge {
			if err := run(ctx, h, "userdel", "--remove", Username); err != nil {
				errs = append(errs, fmt.Errorf("cannot delete the user %s: %w", Username, err))
			} else {
				res.Changes = append(res.Changes, "deleted the user "+Username+" and its home")
			}
		} else if err := run(ctx, h, "usermod", "--lock", "--shell", "/usr/sbin/nologin", Username); err != nil {
			errs = append(errs, fmt.Errorf("cannot lock the user %s: %w", Username, err))
		} else {
			res.Changes = append(res.Changes, "locked the user "+Username)
		}
	}

	if running, reload := sshdState(ctx, h); running && reload != "" && len(res.Changes) > 0 {
		if err := run(ctx, h, "systemctl", "reload", reload); err != nil {
			res.Warnings = append(res.Warnings, "sshd could not reload, so it may still have the old configuration until it restarts: "+err.Error())
		} else {
			res.Changes = append(res.Changes, "reloaded sshd")
		}
	}
	if len(errs) > 0 {
		return res, errors.Join(errs...)
	}
	if len(res.Changes) == 0 {
		res.Changes = append(res.Changes, "nothing to do: SSH access was already off")
	}
	return res, nil
}

// Reassert is what host-sync runs after an update. On a node where SSH access
// is on (the authorized key file is not empty) it rewrites the sshd drop-in,
// and the sudoers file when there is one, if their content differs from what
// this version writes, checks sshd and reloads it; if that fails it puts the
// old files back and returns the error. On a node where access is off it does
// nothing at all.
func Reassert(ctx context.Context, h Host) ([]string, error) {
	if !AccessEnabled(p(h, AuthorizedKeysPath)) {
		return nil, nil
	}
	var tx undo
	changes, err := applyConfig(ctx, h, sudoKeep, &tx)
	if err != nil {
		tx.rollback()
		return nil, err
	}
	if len(changes) == 0 {
		return nil, nil
	}
	sshd, ok := sshdBinary(h)
	if !ok {
		tx.rollback()
		return nil, errors.New("SSH access is on, but sshd is not installed: left its configuration files as they were")
	}
	_, reload := sshdState(ctx, h)
	if err := validateAndReload(ctx, h, sshd, reload); err != nil {
		tx.rollback()
		if reload != "" {
			_ = run(ctx, h, "systemctl", "reload", reload)
		}
		return nil, err
	}
	return changes, nil
}
