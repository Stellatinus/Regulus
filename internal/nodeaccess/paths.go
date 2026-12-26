package nodeaccess

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Where everything of the feature lives on the machine.
const (
	// Username is the dedicated local account, the same on every node.
	Username = "regulus-ssh"
	// HomeDir is the account's home.
	HomeDir = "/var/lib/regulus-ssh"
	// KeyDir holds the authorized key; it is outside the account's home so the
	// account cannot change what lets it in.
	KeyDir = "/etc/regulus/ssh"
	// AuthorizedKeysPath is the one file sshd reads for the account.
	AuthorizedKeysPath = KeyDir + "/authorized_keys"
	// SudoersPath is the sudoers drop-in earlier versions wrote. It is never
	// written now, only removed when it is ours.
	SudoersPath = "/etc/sudoers.d/regulus-ssh"
	// DropInPath is the sshd drop-in with the Match block of the account.
	DropInPath = "/etc/ssh/sshd_config.d/50-regulus.conf"
	// SshdConfigPath is the administrator's main sshd configuration.
	SshdConfigPath = "/etc/ssh/sshd_config"
	// SshdConfigDir is where sshd reads drop-ins from.
	SshdConfigDir = "/etc/ssh/sshd_config.d"
	// HandoffFile is the name of the one-time file, in the agent's data
	// directory, that carries the private key to the agent.
	HandoffFile = "ssh-handoff.json"

	// DefaultAgentUser is the user the agent (and the hub) runs as.
	DefaultAgentUser = "regulus"
	// DefaultSshdPort is where sshd listens when no Port is configured.
	DefaultSshdPort = 22

	authorizedKeyPrefix = "restrict,pty "
	configHeader        = "# Managed by Regulus (regulus node-access). Do not edit: host-sync rewrites this file after an update.\n"
)

// dropInContent is the sshd drop-in. Nothing outside the Match block changes,
// so the administrator's own logins are not touched.
const dropInContent = configHeader + `Match User ` + Username + `
    AuthorizedKeysFile ` + AuthorizedKeysPath + `
    PasswordAuthentication no
    AllowTcpForwarding no
    AllowAgentForwarding no
    X11Forwarding no
    PermitTTY yes
`

// sudoersContent is what earlier versions wrote there; the tests remove it.
const sudoersContent = configHeader + Username + ` ALL=(ALL) NOPASSWD:ALL
`

// Handoff is what Enable leaves for the agent: the key pair and what the hub
// needs to log in. The file is readable by the agent's user only, the agent
// sends it to the hub, and deletes it when the hub confirms.
type Handoff struct {
	Username   string `json:"username"`
	PublicKey  string `json:"public_key"`
	PrivateKey string `json:"private_key"` // PEM, ed25519, no passphrase
	HostKey    string `json:"host_key"`
	Port       int    `json:"port"`
}

// ReadHandoff reads the handoff file in dir. ok is false when there is none.
func ReadHandoff(dir string) (h Handoff, ok bool, err error) {
	data, err := os.ReadFile(filepath.Join(dir, HandoffFile))
	if errors.Is(err, os.ErrNotExist) {
		return h, false, nil
	}
	if err != nil {
		return h, false, err
	}
	if err := json.Unmarshal(data, &h); err != nil {
		return Handoff{}, false, fmt.Errorf("%s is not valid: %w", filepath.Join(dir, HandoffFile), err)
	}
	if h.Username == "" || h.PublicKey == "" || h.PrivateKey == "" {
		return Handoff{}, false, fmt.Errorf("%s is incomplete", filepath.Join(dir, HandoffFile))
	}
	return h, true, nil
}

// RemoveHandoff deletes the handoff file in dir; a missing file is not an
// error.
func RemoveHandoff(dir string) error {
	err := os.Remove(filepath.Join(dir, HandoffFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// AccessEnabled reports whether the authorized key file at path exists and is
// not empty: the node's own record that SSH access is on. The agent reports it
// in every heartbeat.
func AccessEnabled(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

// SSHPort returns the port sshd listens on, read from its configuration under
// root ("" for the real machine): the first global Port line of the main file
// and the drop-ins, 22 when there is none.
func SSHPort(root string) int {
	for _, f := range sshdConfigFiles(root, "") {
		for _, d := range globalDirectives(f) {
			if d.key == "port" && len(d.args) > 0 {
				if n, err := strconv.Atoi(d.args[0]); err == nil && n > 0 && n < 65536 {
					return n
				}
			}
		}
	}
	return DefaultSshdPort
}

type directive struct {
	key  string
	args []string
}

// sshdConfigFiles lists the main sshd configuration and the drop-ins of
// sshd_config.d in the order sshd reads them, without the file named skip.
func sshdConfigFiles(root, skip string) []string {
	files := []string{filepath.Join(root, SshdConfigPath)}
	// The main file usually includes the directory at its top; reading the
	// drop-ins after it is enough here, only the first value of a keyword counts
	// and we look at each file's own global section.
	matches, _ := filepath.Glob(filepath.Join(root, SshdConfigDir, "*.conf"))
	for _, m := range matches {
		if skip != "" && filepath.Base(m) == skip {
			continue
		}
		files = append(files, m)
	}
	return files
}

// globalDirectives returns the directives of a file that come before its first
// Match line (those after it apply only to some connections).
func globalDirectives(file string) []directive {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var out []directive
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		key := strings.ToLower(f[0])
		args := f[1:]
		if strings.Contains(key, "=") { // "Key=value" form
			k, v, _ := strings.Cut(f[0], "=")
			key = strings.ToLower(k)
			args = append([]string{v}, args...)
		} else if len(args) > 0 && args[0] == "=" {
			args = args[1:]
		}
		if key == "match" {
			break
		}
		out = append(out, directive{key: key, args: args})
	}
	return out
}
