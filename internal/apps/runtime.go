package apps

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Runner runs a command and returns what it printed. The tests give it a fake.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

// ExecRunner runs commands on this machine, with a fixed, minimal environment.
type ExecRunner struct{}

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive", "HOME=/root"}
	if home := os.Getenv("HOME"); home != "" && os.Geteuid() != 0 {
		cmd.Env = append(cmd.Env, "HOME="+home)
	}
	return cmd.CombinedOutput()
}

// Runtime is what is known about the container runtime of a machine.
type Runtime struct {
	// Backend is "docker" ("podman" is detected for display only: an app is
	// not run with it yet).
	Backend string `json:"backend"`
	// Installed: the docker program is there. Compose: its Compose plugin
	// answers. Running: the daemon answered the root helper (only the helper
	// can say; the hub reads it from the last status the helper wrote).
	Installed bool `json:"installed"`
	Compose   bool `json:"compose"`
	Running   bool `json:"running"`
	// Checked is true once the helper has looked at the daemon.
	Checked        bool      `json:"checked"`
	CheckedAt      time.Time `json:"checked_at,omitempty"`
	Version        string    `json:"version,omitempty"`
	ComposeVersion string    `json:"compose_version,omitempty"`
	// Podman is set when only podman was found.
	Podman bool `json:"podman,omitempty"`
	// Ready is Installed && Compose && Running.
	Ready bool `json:"ready"`
	// Missing lists what is missing: "docker", "compose", "daemon".
	Missing []string `json:"missing"`
	// Install says what installing Docker here would do.
	Install InstallPlan `json:"install"`
}

// InstallPlan says what installing Docker on this machine does, for the
// confirmation dialog. The package names are fixed here, never taken from a
// request.
type InstallPlan struct {
	Supported bool   `json:"supported"`
	Manager   string `json:"manager,omitempty"` // apt or dnf
	Distro    string `json:"distro,omitempty"`
	// Packages are the ones installed; Compose lists the alternatives tried for
	// the Compose plugin, in order, when the machine has none.
	Packages []string `json:"packages,omitempty"`
	Compose  []string `json:"compose_packages,omitempty"`
	// Reason says, for an unsupported machine, why.
	Reason string `json:"reason,omitempty"`
}

// OSRelease is the part of /etc/os-release that matters.
type OSRelease struct {
	ID, IDLike, VersionID, Pretty string
}

// ReadOSRelease reads path (normally /etc/os-release).
func ReadOSRelease(path string) OSRelease {
	var o OSRelease
	f, err := os.Open(path)
	if err != nil {
		return o
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"'`)
		switch k {
		case "ID":
			o.ID = strings.ToLower(v)
		case "ID_LIKE":
			o.IDLike = strings.ToLower(v)
		case "VERSION_ID":
			o.VersionID = v
		case "PRETTY_NAME":
			o.Pretty = v
		}
	}
	return o
}

func (o OSRelease) is(id string) bool {
	if o.ID == id {
		return true
	}
	for _, f := range strings.Fields(o.IDLike) {
		if f == id {
			return true
		}
	}
	return false
}

// PlanInstall says how Docker would be installed on a machine. Only the
// distributions' own packages are used: nothing is downloaded from anywhere
// else, and no repository or key is added.
func PlanInstall(o OSRelease) InstallPlan {
	name := o.Pretty
	if name == "" {
		name = o.ID
	}
	switch {
	case o.is("debian") || o.is("ubuntu"):
		return InstallPlan{Supported: true, Manager: "apt", Distro: name,
			Packages: []string{"docker.io"}, Compose: []string{"docker-compose-v2", "docker-compose-plugin"}}
	case o.ID == "fedora":
		return InstallPlan{Supported: true, Manager: "dnf", Distro: name,
			Packages: []string{"moby-engine"}, Compose: []string{"docker-compose"}}
	}
	reason := "this system is not supported yet: Regulus installs Docker on Debian, Ubuntu and Fedora; install Docker and its Compose plugin yourself and press Check again"
	return InstallPlan{Supported: false, Distro: name, Reason: reason}
}

// ProbeClient looks at what an unprivileged process can see: the docker
// program and its Compose plugin. It needs no access to the daemon, so the hub
// can run it. The daemon is the helper's to check (CheckDaemon).
func ProbeClient(ctx context.Context, r Runner, osr OSRelease) Runtime {
	rt := Runtime{Backend: "docker", Missing: []string{}, Install: PlanInstall(osr)}
	if out, err := r.Run(ctx, "docker", "--version"); err == nil {
		rt.Installed = true
		rt.Version = parseDockerVersion(string(out))
	} else if _, perr := r.Run(ctx, "podman", "--version"); perr == nil {
		rt.Podman = true
	}
	if rt.Installed {
		if out, err := r.Run(ctx, "docker", "compose", "version", "--short"); err == nil {
			rt.Compose = true
			rt.ComposeVersion = strings.TrimSpace(strings.TrimPrefix(firstLine(string(out)), "v"))
		}
	}
	return rt
}

// CheckDaemon asks the daemon, which needs the socket: only the root helper
// calls it. It returns the server version.
func CheckDaemon(ctx context.Context, r Runner) (version string, ok bool) {
	out, err := r.Run(ctx, "docker", "info", "--format", "{{.ServerVersion}}")
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(firstLine(string(out))), true
}

// Finish fills Ready and Missing from the three facts. When the daemon has
// not been checked it is not reported missing.
func (rt *Runtime) Finish() {
	rt.Missing = []string{}
	if !rt.Installed {
		rt.Missing = append(rt.Missing, "docker")
	}
	if rt.Installed && !rt.Compose {
		rt.Missing = append(rt.Missing, "compose")
	}
	if rt.Installed && rt.Checked && !rt.Running {
		rt.Missing = append(rt.Missing, "daemon")
	}
	rt.Ready = rt.Installed && rt.Compose && rt.Checked && rt.Running
}

// parseDockerVersion reads "Docker version 27.3.1, build ce12230".
func parseDockerVersion(s string) string {
	s = firstLine(s)
	s = strings.TrimPrefix(s, "Docker version ")
	if i := strings.IndexByte(s, ','); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
