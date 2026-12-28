package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

var validPluginID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,39}$`)

// ValidID reports whether id is a valid plugin identifier.
func ValidID(id string) bool {
	return validPluginID.MatchString(id)
}

// PluginUser returns the deterministic Linux system user/group name for a
// plugin id: "regulus-p-" followed by the first 8 hex digits of sha256(id).
// Always 18 characters, within Linux's 31-character username limit (#267).
func PluginUser(id string) string {
	sum := sha256.Sum256([]byte(id))
	return "regulus-p-" + hex.EncodeToString(sum[:])[:8]
}

// ApprovedGrants holds the administrator-approved permissions and resource
// limits for one plugin, used to build its systemd drop-in (#267, #1125).
type ApprovedGrants struct {
	Network        bool
	ReadOnlyPaths  []string
	ReadWritePaths []string
	MemoryMax      string
	CPUQuota       string
	TasksMax       int
	IOWeight       int
}

var forbiddenGrantPrefixes = []string{
	"/var/lib/regulus",
	"/var/lib/regulus-agent",
	"/var/lib/regulus-apps",
	"/var/lib/regulus-plugins",
	"/var/lib/regulus-update",
	DefaultAdminDir,
	"/etc/regulus",
	"/proc",
	"/sys",
	"/dev",
	"/boot",
	"/run/docker.sock",
	"/var/run/docker.sock",
}

// ValidateGrantPath reports whether p is safe to grant to a plugin unit.
// Forbidden host paths (hub data, config, kernel/device trees, container
// runtime sockets) are always refused (ARCH-4, #267).
func ValidateGrantPath(p string) error {
	if !filepath.IsAbs(p) {
		return fmt.Errorf("folder grant %q must be an absolute path", p)
	}
	// The path is written into a unit: whitespace would split it into more
	// paths, a newline into more directives, and % is a systemd specifier.
	if strings.ContainsFunc(p, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune("%\"'\\", r)
	}) {
		return fmt.Errorf("folder grant %q contains a character that is not allowed in a path", p)
	}
	clean := filepath.Clean(p)
	for _, f := range forbiddenGrantPrefixes {
		// A folder that holds a forbidden one would grant it too.
		if clean == f || strings.HasPrefix(clean, f+"/") || strings.HasPrefix(f, strings.TrimSuffix(clean, "/")+"/") {
			return fmt.Errorf("folder grant %q is forbidden", clean)
		}
	}
	return nil
}

// BuildDropIn builds the systemd drop-in content for regulus-plugin@<id>.service
// from the approved grants (never raw manifest requests, #267, #1125).
func BuildDropIn(id string, execStart []string, socketPath, coreVersion string, grants ApprovedGrants) (string, error) {
	if !ValidID(id) {
		return "", fmt.Errorf("invalid plugin id %q", id)
	}
	if len(execStart) == 0 || execStart[0] == "" {
		return "", errors.New("execStart is required")
	}
	for _, p := range grants.ReadOnlyPaths {
		if err := ValidateGrantPath(p); err != nil {
			return "", err
		}
	}
	for _, p := range grants.ReadWritePaths {
		if err := ValidateGrantPath(p); err != nil {
			return "", err
		}
	}

	user := PluginUser(id)
	var b strings.Builder
	b.WriteString("[Service]\n")
	fmt.Fprintf(&b, "User=%s\n", user)
	fmt.Fprintf(&b, "Group=%s\n", user)

	// ExecStart= cleared first per systemd drop-in rules.
	b.WriteString("ExecStart=\n")
	quoted := make([]string, len(execStart))
	for i, arg := range execStart {
		if strings.ContainsAny(arg, " \t\n\"'") {
			quoted[i] = fmt.Sprintf("%q", arg)
		} else {
			quoted[i] = arg
		}
	}
	fmt.Fprintf(&b, "ExecStart=%s\n", strings.Join(quoted, " "))

	if socketPath != "" {
		fmt.Fprintf(&b, "Environment=REGULUS_PLUGIN_SOCKET=%s\n", socketPath)
	}
	fmt.Fprintf(&b, "Environment=REGULUS_PLUGIN_ID=%s\n", id)
	fmt.Fprintf(&b, "Environment=REGULUS_PLUGIN_ROLE=hub\n")
	if coreVersion != "" {
		fmt.Fprintf(&b, "Environment=REGULUS_CORE_VERSION=%s\n", coreVersion)
	}

	if grants.Network {
		b.WriteString("RestrictAddressFamilies=\n")
		b.WriteString("RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6\n")
	} else {
		b.WriteString("RestrictAddressFamilies=\n")
		b.WriteString("RestrictAddressFamilies=AF_UNIX\n")
	}

	if len(grants.ReadOnlyPaths) > 0 {
		b.WriteString("ReadOnlyPaths=")
		for i, p := range grants.ReadOnlyPaths {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(filepath.Clean(p))
		}
		b.WriteByte('\n')
	}
	if len(grants.ReadWritePaths) > 0 {
		b.WriteString("ReadWritePaths=")
		for i, p := range grants.ReadWritePaths {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(filepath.Clean(p))
		}
		b.WriteByte('\n')
	}

	if grants.MemoryMax != "" {
		fmt.Fprintf(&b, "MemoryMax=%s\n", grants.MemoryMax)
	}
	if grants.CPUQuota != "" {
		fmt.Fprintf(&b, "CPUQuota=%s\n", grants.CPUQuota)
	}
	if grants.TasksMax > 0 {
		fmt.Fprintf(&b, "TasksMax=%d\n", grants.TasksMax)
	}
	if grants.IOWeight > 0 {
		fmt.Fprintf(&b, "IOWeight=%d\n", grants.IOWeight)
	}

	return b.String(), nil
}

// WriteDropIn writes the per-plugin systemd drop-in under systemdDir.
func WriteDropIn(systemdDir, id, content string) error {
	if !ValidID(id) {
		return fmt.Errorf("invalid plugin id %q", id)
	}
	dir := filepath.Join(systemdDir, fmt.Sprintf("regulus-plugin@%s.service.d", id))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "override.conf"), []byte(content), 0o644)
}

// BuildSocketUnit generates a systemd .socket unit so the hub can reach a
// plugin running as its own user without adding the plugin to the hub's group.
// The socket is owned by the plugin user and readable/writable by hubGroup (0660).
func BuildSocketUnit(id, socketPath, hubGroup string) (string, error) {
	if !ValidID(id) {
		return "", fmt.Errorf("invalid plugin id %q", id)
	}
	if !filepath.IsAbs(socketPath) {
		return "", fmt.Errorf("socket path %q must be absolute", socketPath)
	}
	if hubGroup == "" || strings.ContainsAny(hubGroup, " \t\n\r") {
		return "", fmt.Errorf("invalid hub group %q", hubGroup)
	}
	user := PluginUser(id)
	var b strings.Builder
	b.WriteString("[Unit]\n")
	fmt.Fprintf(&b, "Description=Regulus plugin socket (%s)\n\n", id)
	b.WriteString("[Socket]\n")
	fmt.Fprintf(&b, "ListenStream=%s\n", filepath.Clean(socketPath))
	fmt.Fprintf(&b, "SocketUser=%s\n", user)
	fmt.Fprintf(&b, "SocketGroup=%s\n", hubGroup)
	b.WriteString("SocketMode=0660\n")
	b.WriteString("DirectoryMode=0755\n")
	b.WriteString("RemoveOnStop=yes\n\n")
	b.WriteString("[Install]\n")
	b.WriteString("WantedBy=sockets.target\n")
	return b.String(), nil
}

// WriteSocketUnit writes the per-plugin systemd .socket unit under systemdDir.
func WriteSocketUnit(systemdDir, id, content string) error {
	if !ValidID(id) {
		return fmt.Errorf("invalid plugin id %q", id)
	}
	if err := os.MkdirAll(systemdDir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(systemdDir, fmt.Sprintf("regulus-plugin@%s.socket", id))
	return os.WriteFile(path, []byte(content), 0o644)
}

// RemoveSocketUnit removes the per-plugin systemd .socket unit under systemdDir.
func RemoveSocketUnit(systemdDir, id string) error {
	if !ValidID(id) {
		return fmt.Errorf("invalid plugin id %q", id)
	}
	path := filepath.Join(systemdDir, fmt.Sprintf("regulus-plugin@%s.socket", id))
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
