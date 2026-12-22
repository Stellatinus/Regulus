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
	clean := filepath.Clean(p)
	for _, f := range forbiddenGrantPrefixes {
		if clean == f || strings.HasPrefix(clean, f+"/") {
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
