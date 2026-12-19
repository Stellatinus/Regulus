package apps

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	// The range of Regulus versions has the same syntax as a plugin's requires,
	// and one parser serves both (docs/apps.md, "The app manifest").
	"github.com/CodexCircle/Regulus/internal/plugin"
)

// MaxManifest is the largest manifest accepted, in bytes. The request the hub
// leaves for the helper must stay small (internal/update.ReadControl reads at
// most 64 KiB), and an app's Compose file is a few hundred lines at most.
const MaxManifest = 48 << 10

// Mode says whose manifest it is.
type Mode int

const (
	// Official is a manifest of the catalog: it needs x-regulus with an id, a
	// version and a title and description in English and Italian, every image
	// pinned by digest, and no host path at all (only {{ volume.x }}).
	Official Mode = iota
	// Custom is the administrator's own Compose file (#738): x-regulus is
	// optional, an image pinned by a tag is a warning, and a named volume or a
	// path inside the app's directory is allowed. Every refusal of an official
	// manifest that concerns the host's safety stays.
	Custom
	// Automated is a Compose file rendered from an automated app (#810, #1202):
	// like Custom for host safety and optional x-regulus, except every image
	// must be pinned by digest (an unresolved image is refused).
	Automated
)

// Level of a finding.
type Level string

const (
	// LevelError refuses the manifest as a whole.
	LevelError Level = "error"
	// LevelWarning is shown to the administrator and does not refuse.
	LevelWarning Level = "warning"
)

// Codes of a Finding, for a translation in the dashboard
// (`apps.finding.<code>`); both languages have a text for each.
const (
	CodeYAMLInvalid      = "yaml_invalid"       // detail
	CodeTooLarge         = "too_large"          //
	CodeNotOneDocument   = "not_one_document"   //
	CodeTopLevelKey      = "top_level_key"      // key
	CodeNoServices       = "no_services"        //
	CodeServiceNotMap    = "service_not_map"    // service
	CodeServiceKey       = "service_key"        // service, key
	CodeRefusedKey       = "refused_key"        // service, key, why
	CodeNetworkMode      = "network_mode"       // service, value
	CodeCapability       = "capability"         // service, value
	CodeSecurityOpt      = "security_opt"       // service, value
	CodeSocketMount      = "socket_mount"       // service, value
	CodeHostPath         = "host_path"          // service, value
	CodeVolumeUndeclared = "volume_undeclared"  // service, value
	CodeVolumeSyntax     = "volume_syntax"      // service, value
	CodeImageMissing     = "image_missing"      // service
	CodeImageNotPinned   = "image_not_pinned"   // service, value
	CodeImageDigest      = "image_digest"       // service, value
	CodeSecretValue      = "secret_value"       // service, key
	CodePortSyntax       = "port_syntax"        // service, value
	CodeNameInvalid      = "name_invalid"       // value
	CodeNameMismatch     = "name_mismatch"      // value, other
	CodeRegulusMissing   = "regulus_missing"    //
	CodeRegulusKey       = "regulus_key"        // detail
	CodeRegulusInvalid   = "regulus_invalid"    // key, detail
	CodeTitleMissing     = "title_missing"      // key, value (the language)
	CodeRequiresUnknown  = "requires_unknown"   // value
	CodePermissionUnknow = "permission_unknown" // value
	CodeTemplateUnknown  = "template_unknown"   // service, value
	CodeResourceNotYet   = "resource_not_yet"   // service, value
	CodeVolumeNotDeclare = "volume_role"        // value
	CodeRegulusRange     = "regulus_range"      // value
	CodePublishInvalid   = "publish_invalid"    // detail
	CodeLimitsInvalid    = "limits_invalid"     // detail
	CodeBackupInvalid    = "backup_invalid"     // key
	CodeSizeHint         = "size_hint"          // value
)

// Finding is one thing the validator found: a refusal (LevelError) or a
// warning. Message is in English; Code and Args say the same for a
// translation.
type Finding struct {
	Level   Level             `json:"level"`
	Code    string            `json:"code"`
	Service string            `json:"service,omitempty"`
	Message string            `json:"message"`
	Args    map[string]string `json:"args,omitempty"`
}

// Port is one published port of a service.
type Port struct {
	Service   string `json:"service"`
	Host      string `json:"host,omitempty"` // empty: chosen by the runtime
	Container string `json:"container"`
	Protocol  string `json:"protocol"`
	// BindAddress is the address the port is published on; empty means every
	// interface, which the runtime does by default.
	BindAddress string `json:"bind_address,omitempty"`
}

// VolumeUse is one mount of a service, as the dialog shows it.
type VolumeUse struct {
	Service string `json:"service"`
	// Kind is "volume" ({{ volume.x }}), "named" (a named volume of the file),
	// "path" (a directory inside the app's directory) or "tmpfs".
	Kind     string `json:"kind"`
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only,omitempty"`
}

// Summary is what the manifest asks for, for the install dialog.
type Summary struct {
	Services []string    `json:"services"`
	Images   []string    `json:"images"`
	Ports    []Port      `json:"ports"`
	Volumes  []VolumeUse `json:"volumes"`
	Requires []string    `json:"requires"`
}

// Regulus is the x-regulus key. A key it does not know is refused (the file is
// decoded with KnownFields), so a manifest cannot ask for something Regulus
// does not understand.
type Regulus struct {
	ID          string            `yaml:"id" json:"id"`
	Version     string            `yaml:"version" json:"version"`
	Title       map[string]string `yaml:"title" json:"title,omitempty"`
	Description map[string]string `yaml:"description" json:"description,omitempty"`
	Icon        string            `yaml:"icon" json:"icon,omitempty"`
	// Requires lists what the machine must have: "container-runtime" is the
	// first kind (docs/apps.md, "Requirements").
	Requires    []string                 `yaml:"requires" json:"requires,omitempty"`
	Volumes     map[string]RegulusVolume `yaml:"volumes" json:"volumes,omitempty"`
	Secrets     map[string]RegulusSecret `yaml:"secrets" json:"secrets,omitempty"`
	Resources   map[string]yaml.Node     `yaml:"resources" json:"-"`
	Permissions []string                 `yaml:"permissions" json:"permissions,omitempty"`
	// Regulus is the range of Regulus releases the app works with, for example
	// ">=0.4.0". Empty means any. It is in the manifest and not only in the
	// catalog (docs/decisions/ecosystem/apps/0760-apps-validator-accepts-requests-design.md, "Apps: the validator accepts the requests of
	// the design (#760)").
	Regulus string `yaml:"regulus" json:"regulus,omitempty"`
	// Publish is the address the app asks the reverse proxy for: shown to the
	// administrator, approved or refused, never applied by the manifest.
	Publish *RegulusPublish `yaml:"publish" json:"publish,omitempty"`
	// Limits are the CPU and memory limits of the app's containers.
	Limits *RegulusLimits `yaml:"limits" json:"limits,omitempty"`
	// Backup says how a backup copy of the app's volumes stays consistent.
	Backup *RegulusBackup `yaml:"backup" json:"backup,omitempty"`
}

// RegulusPublish is an app's request to the reverse proxy manager: the address
// it is reachable at, its port inside the container and its path.
type RegulusPublish struct {
	Host string `yaml:"host" json:"host"`
	Port int    `yaml:"port" json:"port"`
	Path string `yaml:"path" json:"path,omitempty"`
}

// RegulusLimits are the limits of an app's containers. Memory is written with
// a unit (1GiB, 512MiB); zero means the manifest does not set it.
type RegulusLimits struct {
	Memory string  `yaml:"memory" json:"memory,omitempty"`
	CPUs   float64 `yaml:"cpus" json:"cpus,omitempty"`
}

// RegulusBackup says how a backup reads the app's data: stop the app, run a
// dump inside it, or take a snapshot of the volume (docs/apps.md, "Redundancy
// and backup").
type RegulusBackup struct {
	Consistency string `yaml:"consistency" json:"consistency"`
}

// RegulusVolume declares a volume an app uses.
type RegulusVolume struct {
	// Role is "configuration" or "data" (both are backed up) or "cache".
	Role string `yaml:"role" json:"role"`
	// SizeHint is how much space the volume is expected to take, for the
	// install dialog: a hint, never a limit.
	SizeHint string `yaml:"size_hint" json:"size_hint,omitempty"`
}

// RegulusSecret declares a secret: generated by Regulus (Generate is its
// length in bytes) or typed by the administrator at install time (Prompt). It
// is never written in the manifest.
type RegulusSecret struct {
	Generate int  `yaml:"generate" json:"generate,omitempty"`
	Prompt   bool `yaml:"prompt" json:"prompt,omitempty"`
}

// Known kinds of requirement and the permissions an app may ask for.
var (
	knownRequires    = map[string]bool{RequireContainerRuntime: true}
	knownPermissions = map[string]bool{"network.lan": true}
	volumeRoles      = map[string]bool{"configuration": true, "data": true, "cache": true}
	// backupConsistency is what x-regulus.backup.consistency may say.
	backupConsistency = map[string]bool{"stop": true, "dump": true, "snapshot": true}
)

// RequireContainerRuntime is the requirement of an app that runs in a
// container: a runtime (Docker) and its Compose plugin.
const RequireContainerRuntime = "container-runtime"

// Manifest is a parsed manifest.
type Manifest struct {
	// ID is the app id and the Compose project name (without the prefix the
	// helper adds).
	ID      string
	Regulus Regulus
	// Text is the file as it was given.
	Text string
	// Custom is true for the administrator's own file.
	Custom bool
	// Services is the file's services, by name, as decoded.
	Services map[string]map[string]any
}

// Check is what Parse returns: the manifest when it has no error, the
// findings (errors and warnings) and the summary of what it asks for.
type Check struct {
	Manifest *Manifest `json:"-"`
	Findings []Finding `json:"findings"`
	Summary  Summary   `json:"summary"`
	// ID is the app id, when it could be found.
	ID string `json:"id,omitempty"`
}

// OK reports whether nothing refuses the manifest.
func (r Check) OK() bool {
	for _, f := range r.Findings {
		if f.Level == LevelError {
			return false
		}
	}
	return true
}

// Errors returns the findings that refuse the manifest.
func (r Check) Errors() []Finding {
	var out []Finding
	for _, f := range r.Findings {
		if f.Level == LevelError {
			out = append(out, f)
		}
	}
	return out
}

// Error is nil for an accepted manifest, else the first refusal.
func (r Check) Error() error {
	if es := r.Errors(); len(es) > 0 {
		return errors.New(es[0].Message)
	}
	return nil
}

var (
	idRE        = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,38}$`)
	digestRE    = regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)
	templateRE  = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.-]+)\s*\}\}`)
	versionRE   = regexp.MustCompile(`^\d+\.\d+\.\d+(-(alpha|beta)\.\d+)?$`)
	secretKeyRE = regexp.MustCompile(`(?i)(PASSWORD|PASSWD|SECRET|TOKEN|API_?KEY|PRIVATE_?KEY|CREDENTIAL)`)
	// hostRE is the address an app asks to be published at: a host name, never
	// a scheme, a path or a port (those have their own keys).
	hostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
)

// maxCPUs bounds x-regulus.limits.cpus: a manifest cannot ask for a machine
// no server has.
const maxCPUs = 256

// maxMemory bounds x-regulus.limits.memory, in bytes (1 TiB).
const maxMemory = 1 << 40

// ValidID reports whether id can be an app id and a Compose project name.
func ValidID(id string) bool { return idRE.MatchString(id) }

// topLevelKeys are the keys of a manifest. "version" is the obsolete Compose
// key, accepted and ignored.
var topLevelKeys = map[string]bool{"name": true, "services": true, "volumes": true, "networks": true, "version": true, "x-regulus": true}

// serviceKeys is every key of a service that is accepted. Whatever is not here
// is refused, so a new Compose key never lets something through by being new.
var serviceKeys = map[string]bool{
	"image": true, "command": true, "entrypoint": true, "environment": true, "ports": true, "expose": true,
	"volumes": true, "restart": true, "healthcheck": true, "depends_on": true, "networks": true,
	"user": true, "working_dir": true, "labels": true, "cap_drop": true, "read_only": true, "tmpfs": true,
	"stop_grace_period": true, "stop_signal": true, "init": true, "hostname": true, "mem_limit": true,
	"cpus": true, "mem_reservation": true, "pids_limit": true, "logging": true, "ulimits": true,
	"extra_hosts": true, "dns": true, "tty": true, "stdin_open": true, "platform": true, "pull_policy": true,
	"cap_add": true, "security_opt": true, "network_mode": true, "profiles": true,
}

// refusedKeys are the keys that are refused with a reason, as the container
// manager's validator refuses them (docs/managers-and-apps.md).
var refusedKeys = map[string]string{
	"privileged":     "privileged mode gives the container the whole machine",
	"build":          "an app uses a published image; a build runs code from the file",
	"devices":        "a device is a declared resource, not a line in a file",
	"pid":            "the host's process namespace is not shared",
	"ipc":            "the host's IPC namespace is not shared",
	"uts":            "the host's UTS namespace is not shared",
	"userns_mode":    "user namespaces are chosen by Regulus",
	"cgroup_parent":  "cgroups are managed by Regulus",
	"cgroup":         "cgroups are managed by Regulus",
	"volumes_from":   "volumes are shared by declaring them",
	"env_file":       "a file outside the app's directory is not read",
	"sysctls":        "kernel settings are not changed by an app",
	"runtime":        "the runtime is chosen by Regulus",
	"container_name": "container names are chosen by Regulus",
	"group_add":      "groups of the host are not added",
	"extends":        "a file outside the app's directory is not read",
	"deploy":         "orchestrator settings are not used; use limits",
	"configs":        "host files are not mounted",
	"secrets":        "secrets are declared in x-regulus and never written in the file",
}

// Parse reads a manifest and says what is wrong with it and what it asks for.
// name is the app id for a custom app whose file has no x-regulus (it may be
// empty for an official manifest, whose id is in the file).
func Parse(data []byte, mode Mode, name string) Check {
	res := Check{Summary: Summary{Services: []string{}, Images: []string{}, Ports: []Port{}, Volumes: []VolumeUse{}, Requires: []string{}}}
	add := func(level Level, code, service, msg string, kv ...string) {
		f := Finding{Level: level, Code: code, Service: service, Message: msg}
		if len(kv) > 0 {
			f.Args = map[string]string{}
			for i := 0; i+1 < len(kv); i += 2 {
				f.Args[kv[i]] = kv[i+1]
			}
		}
		res.Findings = append(res.Findings, f)
	}
	fail := func(code, service, msg string, kv ...string) { add(LevelError, code, service, msg, kv...) }
	warn := func(code, service, msg string, kv ...string) { add(LevelWarning, code, service, msg, kv...) }

	if len(data) > MaxManifest {
		fail(CodeTooLarge, "", fmt.Sprintf("the file is larger than %d KiB", MaxManifest>>10))
		return res
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		fail(CodeYAMLInvalid, "", "the file is not valid YAML: "+firstLine(err.Error()), "detail", firstLine(err.Error()))
		return res
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		fail(CodeNotOneDocument, "", "the file must hold one YAML document")
		return res
	}
	if doc == nil {
		doc = map[string]any{}
	}
	custom := mode == Custom || mode == Automated

	for _, k := range sortedKeys(doc) {
		if !topLevelKeys[k] {
			fail(CodeTopLevelKey, "", fmt.Sprintf("the top-level key %q is not accepted", k), "key", k)
		}
	}

	// x-regulus
	var reg Regulus
	hasReg := false
	if node, ok := doc["x-regulus"]; ok {
		hasReg = true
		raw, _ := yaml.Marshal(node)
		d := yaml.NewDecoder(bytes.NewReader(raw))
		d.KnownFields(true)
		if err := d.Decode(&reg); err != nil {
			fail(CodeRegulusKey, "", "x-regulus: "+firstLine(err.Error()), "detail", firstLine(err.Error()))
		}
	}
	if !hasReg && !custom {
		fail(CodeRegulusMissing, "", "an official manifest needs the x-regulus key")
	}

	// The id.
	composeName, _ := doc["name"].(string)
	id := reg.ID
	if id == "" {
		id = name
	}
	if id == "" {
		id = composeName
	}
	switch {
	case id == "":
		fail(CodeNameInvalid, "", "the app has no name", "value", "")
	case !idRE.MatchString(id):
		fail(CodeNameInvalid, "", fmt.Sprintf("%q cannot be an app name: use 2 to 39 lowercase letters, digits, - or _, starting with a letter or digit", id), "value", id)
	default:
		res.ID = id
	}
	if composeName != "" && reg.ID != "" && composeName != reg.ID {
		fail(CodeNameMismatch, "", fmt.Sprintf("name %q and x-regulus.id %q must be the same", composeName, reg.ID), "value", composeName, "other", reg.ID)
	}
	if custom && name != "" && composeName != "" && composeName != name {
		// The project name is the one the administrator chose; the file's own
		// name is ignored by the helper, so say so.
		warn(CodeNameMismatch, "", fmt.Sprintf("the file says name %q; the app is called %q", composeName, name), "value", composeName, "other", name)
	}

	// x-regulus content.
	if hasReg {
		if !custom || reg.Version != "" {
			if !versionRE.MatchString(reg.Version) {
				if !custom {
					fail(CodeRegulusInvalid, "", "x-regulus.version must be like 1.4.0, 1.4.0-beta.1 or 1.4.0-alpha.1", "key", "version")
				} else {
					fail(CodeRegulusInvalid, "", "x-regulus.version must be like 1.4.0", "key", "version")
				}
			}
		}
		if !custom {
			for _, lang := range []string{"en", "it"} {
				if strings.TrimSpace(reg.Title[lang]) == "" {
					fail(CodeTitleMissing, "", "x-regulus.title needs a text in "+lang, "key", "title", "value", lang)
				}
				if strings.TrimSpace(reg.Description[lang]) == "" {
					fail(CodeTitleMissing, "", "x-regulus.description needs a text in "+lang, "key", "description", "value", lang)
				}
			}
		}
		for _, r := range reg.Requires {
			if !knownRequires[r] {
				fail(CodeRequiresUnknown, "", fmt.Sprintf("x-regulus.requires: %q is not a requirement Regulus knows", r), "value", r)
			}
		}
		for _, p := range reg.Permissions {
			if !knownPermissions[p] {
				fail(CodePermissionUnknow, "", fmt.Sprintf("x-regulus.permissions: %q is not a permission Regulus knows", p), "value", p)
			}
		}
		for _, vn := range sortedKeys(reg.Volumes) {
			if !volumeRoles[reg.Volumes[vn].Role] {
				fail(CodeVolumeNotDeclare, "", fmt.Sprintf("x-regulus.volumes.%s.role must be configuration, data or cache", vn), "value", vn)
			}
			if h := reg.Volumes[vn].SizeHint; h != "" {
				if _, err := parseSize(h); err != nil {
					fail(CodeSizeHint, "", fmt.Sprintf("x-regulus.volumes.%s.size_hint: %v", vn, err), "value", vn)
				}
			}
		}
		if reg.Regulus != "" {
			if _, err := plugin.ParseRange(reg.Regulus); err != nil {
				fail(CodeRegulusRange, "", fmt.Sprintf("x-regulus.regulus: %v", err), "value", reg.Regulus)
			}
		}
		if p := reg.Publish; p != nil {
			switch {
			case strings.TrimSpace(p.Host) == "":
				fail(CodePublishInvalid, "", "x-regulus.publish: host must be the address the app is published at, such as radarr or media.example.org", "detail", "host is missing")
			case !hostRE.MatchString(p.Host):
				fail(CodePublishInvalid, "", fmt.Sprintf("x-regulus.publish.host: %q is not a host name (no scheme, port or path)", p.Host), "detail", fmt.Sprintf("host %q", p.Host))
			}
			if p.Port < 1 || p.Port > 65535 {
				fail(CodePublishInvalid, "", fmt.Sprintf("x-regulus.publish.port: %d is not a port number", p.Port), "detail", fmt.Sprintf("port %d", p.Port))
			}
			if p.Path != "" && (!strings.HasPrefix(p.Path, "/") || strings.ContainsAny(p.Path, " ?#")) {
				fail(CodePublishInvalid, "", fmt.Sprintf("x-regulus.publish.path: %q must start with / and hold no space, ? or #", p.Path), "detail", fmt.Sprintf("path %q", p.Path))
			}
		}
		if l := reg.Limits; l != nil {
			if l.Memory == "" && l.CPUs == 0 {
				fail(CodeLimitsInvalid, "", "x-regulus.limits must name memory, cpus or both", "detail", "nothing is set")
			}
			if l.Memory != "" {
				if n, err := parseSize(l.Memory); err != nil {
					fail(CodeLimitsInvalid, "", "x-regulus.limits.memory: "+err.Error(), "detail", err.Error())
				} else if n > maxMemory {
					fail(CodeLimitsInvalid, "", fmt.Sprintf("x-regulus.limits.memory: %s is more than the 1 TiB an app may ask for", l.Memory), "detail", fmt.Sprintf("memory %s", l.Memory))
				}
			}
			if l.CPUs < 0 || l.CPUs > maxCPUs {
				fail(CodeLimitsInvalid, "", fmt.Sprintf("x-regulus.limits.cpus: %g must be more than 0 and at most %d", l.CPUs, maxCPUs), "detail", fmt.Sprintf("cpus %g", l.CPUs))
			}
		}
		if b := reg.Backup; b != nil && !backupConsistency[b.Consistency] {
			fail(CodeBackupInvalid, "", fmt.Sprintf("x-regulus.backup.consistency: %q must be stop, dump or snapshot", b.Consistency), "key", b.Consistency)
		}
		if len(reg.Resources) > 0 {
			fail(CodeResourceNotYet, "", "x-regulus.resources is not supported yet: an app that needs a directory of the machine cannot be installed from here (#739)", "value", "resources")
		}
	}
	// Every app of the series runs in a container, so it requires a runtime
	// whether or not the file says so.
	res.Summary.Requires = appendUnique(reg.Requires, RequireContainerRuntime)

	// Top-level volumes, for named volumes.
	namedVolumes := map[string]bool{}
	if vs, ok := doc["volumes"].(map[string]any); ok {
		for _, n := range sortedKeys(vs) {
			namedVolumes[n] = true
			if m, ok := vs[n].(map[string]any); ok {
				if _, bad := m["driver_opts"]; bad {
					fail(CodeRefusedKey, "", "volumes."+n+".driver_opts can mount a host path", "key", "volumes."+n+".driver_opts", "why", "driver options can mount a host path")
				}
				if d, ok := m["driver"].(string); ok && d != "local" {
					fail(CodeRefusedKey, "", "volumes."+n+".driver is not local", "key", "volumes."+n+".driver", "why", "only the local driver is used")
				}
				if ext, ok := m["external"]; ok && ext != false {
					fail(CodeRefusedKey, "", "volumes."+n+".external is not accepted", "key", "volumes."+n+".external", "why", "an app does not use a volume it does not own")
				}
			}
		}
	}
	if ns, ok := doc["networks"].(map[string]any); ok {
		for _, n := range sortedKeys(ns) {
			if m, ok := ns[n].(map[string]any); ok {
				for _, bad := range []string{"external", "driver", "driver_opts", "ipam", "attachable"} {
					if _, has := m[bad]; has {
						fail(CodeRefusedKey, "", "networks."+n+"."+bad+" is not accepted", "key", "networks."+n+"."+bad, "why", "networks between apps are created by Regulus (#744)")
					}
				}
			}
		}
	}

	// Services.
	services, _ := doc["services"].(map[string]any)
	if len(services) == 0 {
		fail(CodeNoServices, "", "the file has no services")
	}
	svcNames := sortedKeys(services)
	svcs := map[string]map[string]any{}
	for _, sn := range svcNames {
		svc, ok := services[sn].(map[string]any)
		if !ok {
			fail(CodeServiceNotMap, sn, fmt.Sprintf("service %s must be a mapping", sn), "service", sn)
			continue
		}
		svcs[sn] = svc
		res.Summary.Services = append(res.Summary.Services, sn)
		checkService(sn, svc, mode, reg, namedVolumes, &res, fail, warn)
	}

	if !res.OK() {
		return res
	}
	res.Manifest = &Manifest{ID: id, Regulus: reg, Text: string(data), Custom: custom, Services: svcs}
	return res
}

func checkService(sn string, svc map[string]any, mode Mode, reg Regulus, named map[string]bool, res *Check,
	fail func(code, service, msg string, kv ...string), warn func(code, service, msg string, kv ...string)) {
	custom := mode == Custom || mode == Automated
	for _, k := range sortedKeys(svc) {
		if why, bad := refusedKeys[k]; bad {
			fail(CodeRefusedKey, sn, fmt.Sprintf("service %s: %s is refused: %s", sn, k, why), "service", sn, "key", k, "why", why)
			continue
		}
		if !serviceKeys[k] {
			fail(CodeServiceKey, sn, fmt.Sprintf("service %s: the key %q is not accepted", sn, k), "service", sn, "key", k)
		}
	}
	if v, ok := svc["privileged"]; ok && v != false { // unreachable (refused above) but explicit
		fail(CodeRefusedKey, sn, "privileged is refused", "service", sn, "key", "privileged", "why", refusedKeys["privileged"])
	}

	// network_mode: only "none" keeps the container off the host's network.
	if v, ok := svc["network_mode"]; ok {
		if s, _ := v.(string); s != "none" {
			fail(CodeNetworkMode, sn, fmt.Sprintf("service %s: network_mode %q is refused (host and shared network modes bypass the firewall)", sn, fmt.Sprint(v)), "service", sn, "value", fmt.Sprint(v))
		}
	}
	// Capabilities.
	for _, c := range stringList(svc["cap_add"]) {
		if strings.ToUpper(strings.TrimPrefix(strings.ToUpper(c), "CAP_")) != "NET_BIND_SERVICE" {
			fail(CodeCapability, sn, fmt.Sprintf("service %s: the capability %s is refused (only NET_BIND_SERVICE is allowed)", sn, c), "service", sn, "value", c)
		}
	}
	for _, o := range stringList(svc["security_opt"]) {
		if o != "no-new-privileges:true" && o != "no-new-privileges" {
			fail(CodeSecurityOpt, sn, fmt.Sprintf("service %s: security_opt %q is refused", sn, o), "service", sn, "value", o)
		}
	}

	// The image.
	img, _ := svc["image"].(string)
	switch {
	case img == "":
		fail(CodeImageMissing, sn, fmt.Sprintf("service %s has no image", sn), "service", sn)
	case digestRE.MatchString(img):
		res.Summary.Images = appendUnique(res.Summary.Images, img)
	case strings.Contains(img, "@"):
		fail(CodeImageDigest, sn, fmt.Sprintf("service %s: the image %q has a digest that is not sha256:<64 hex digits>", sn, img), "service", sn, "value", img)
	case mode == Custom:
		res.Summary.Images = appendUnique(res.Summary.Images, img)
		warn(CodeImageNotPinned, sn, fmt.Sprintf("service %s: the image %q is chosen by a tag, which can move; pin it with @sha256:… to run exactly what you checked", sn, img), "service", sn, "value", img)
	default:
		fail(CodeImageNotPinned, sn, fmt.Sprintf("service %s: the image %q is not pinned by digest (name@sha256:…)", sn, img), "service", sn, "value", img)
	}

	// Environment: a secret must never be a value in the file.
	for _, kv := range envPairs(svc["environment"]) {
		if secretKeyRE.MatchString(kv[0]) && kv[1] != "" && !templateRE.MatchString(kv[1]) {
			msg := fmt.Sprintf("service %s: %s looks like a secret and has its value in the file; use a secret of x-regulus ({{ secret.name }})", sn, kv[0])
			if custom {
				warn(CodeSecretValue, sn, msg, "service", sn, "key", kv[0])
			} else {
				fail(CodeSecretValue, sn, msg, "service", sn, "key", kv[0])
			}
		}
	}

	// Ports.
	for _, raw := range asList(svc["ports"]) {
		p, err := parsePort(sn, raw)
		if err != nil {
			fail(CodePortSyntax, sn, fmt.Sprintf("service %s: the port %v is not valid: %v", sn, raw, err), "service", sn, "value", fmt.Sprint(raw))
			continue
		}
		res.Summary.Ports = append(res.Summary.Ports, p)
	}

	// Volumes.
	for _, raw := range asList(svc["volumes"]) {
		v, err := parseVolume(sn, raw)
		if err != nil {
			fail(CodeVolumeSyntax, sn, fmt.Sprintf("service %s: the volume %v is not valid: %v", sn, raw, err), "service", sn, "value", fmt.Sprint(raw))
			continue
		}
		checkVolume(sn, v, custom, reg, named, res, fail)
	}
	for _, t := range stringList(svc["tmpfs"]) {
		res.Summary.Volumes = append(res.Summary.Volumes, VolumeUse{Service: sn, Kind: "tmpfs", Target: strings.SplitN(t, ":", 2)[0]})
	}

	// Templates in the service must be ones Regulus fills in.
	if raw, err := yaml.Marshal(svc); err == nil {
		for _, m := range templateRE.FindAllStringSubmatch(string(raw), -1) {
			if !knownTemplate(m[1], reg) {
				fail(CodeTemplateUnknown, sn, fmt.Sprintf("service %s: {{ %s }} is not a value Regulus fills in", sn, m[1]), "service", sn, "value", m[1])
			}
		}
	}
}

func checkVolume(sn string, v VolumeUse, custom bool, reg Regulus, named map[string]bool, res *Check,
	fail func(code, service, msg string, kv ...string)) {
	src := v.Source
	if strings.Contains(src, "{{") {
		m := templateRE.FindStringSubmatch(src)
		if m == nil || templateRE.ReplaceAllString(src, "") != "" {
			fail(CodeTemplateUnknown, sn, fmt.Sprintf("service %s: the volume source %q must be exactly one {{ volume.x }}", sn, src), "service", sn, "value", src)
			res.Summary.Volumes = append(res.Summary.Volumes, v)
			return
		}
		name := m[1]
		switch {
		case strings.HasPrefix(name, "volume."):
			vn := strings.TrimPrefix(name, "volume.")
			if _, ok := reg.Volumes[vn]; !ok {
				fail(CodeVolumeUndeclared, sn, fmt.Sprintf("service %s mounts {{ %s }} but x-regulus.volumes does not declare %q", sn, name, vn), "service", sn, "value", vn)
			}
			v.Kind = "volume"
			v.Source = vn
		case strings.HasPrefix(name, "resource."):
			fail(CodeResourceNotYet, sn, fmt.Sprintf("service %s mounts {{ %s }}: resources are not supported yet", sn, name), "service", sn, "value", name)
		default:
			fail(CodeTemplateUnknown, sn, fmt.Sprintf("service %s: {{ %s }} cannot be a volume", sn, name), "service", sn, "value", name)
		}
		res.Summary.Volumes = append(res.Summary.Volumes, v)
		return
	}
	switch {
	case isSocketPath(src):
		fail(CodeSocketMount, sn, fmt.Sprintf("service %s mounts %s: the container runtime's socket is never given to an app", sn, src), "service", sn, "value", src)
	case strings.HasPrefix(src, "/") || strings.HasPrefix(src, "~") || strings.HasPrefix(src, "$"):
		fail(CodeHostPath, sn, fmt.Sprintf("service %s mounts the host path %s; an app mounts only its own volumes", sn, src), "service", sn, "value", src)
	case strings.HasPrefix(src, ".") || strings.Contains(src, "/"):
		// A relative path is inside the app's directory, for a custom app only.
		clean := cleanRel(src)
		if !custom || clean == "" {
			fail(CodeHostPath, sn, fmt.Sprintf("service %s mounts the path %s; an app mounts only its own volumes", sn, src), "service", sn, "value", src)
			break
		}
		v.Kind, v.Source = "path", clean
	default:
		if !named[src] {
			fail(CodeVolumeUndeclared, sn, fmt.Sprintf("service %s mounts the volume %q but the file does not declare it under volumes:", sn, src), "service", sn, "value", src)
			break
		}
		if !custom {
			fail(CodeVolumeUndeclared, sn, fmt.Sprintf("service %s mounts the named volume %q; an official app uses {{ volume.x }}", sn, src), "service", sn, "value", src)
			break
		}
		v.Kind = "named"
	}
	res.Summary.Volumes = append(res.Summary.Volumes, v)
}

func knownTemplate(name string, reg Regulus) bool {
	switch {
	case name == "app.uid" || name == "app.gid":
		return true
	case strings.HasPrefix(name, "volume."):
		_, ok := reg.Volumes[strings.TrimPrefix(name, "volume.")]
		return ok
	case strings.HasPrefix(name, "secret."):
		_, ok := reg.Secrets[strings.TrimPrefix(name, "secret.")]
		return ok
	}
	return false
}

// cleanRel returns a relative path with no ".." and no leading "./", or "" if
// it leaves the directory.
func cleanRel(p string) string {
	parts := strings.Split(p, "/")
	var out []string
	for _, s := range parts {
		switch s {
		case "", ".":
		case "..":
			return ""
		default:
			out = append(out, s)
		}
	}
	return strings.Join(out, "/")
}

func isSocketPath(p string) bool {
	l := strings.ToLower(p)
	return strings.Contains(l, "docker.sock") || strings.Contains(l, "podman.sock") || strings.Contains(l, "containerd.sock") ||
		strings.Contains(l, "crio.sock") || l == "/var/run" || l == "/run" || strings.HasPrefix(l, "/var/run/") || strings.HasPrefix(l, "/run/")
}

// parsePort reads a short or a long port.
func parsePort(sn string, raw any) (Port, error) {
	p := Port{Service: sn, Protocol: "tcp"}
	switch v := raw.(type) {
	case int:
		p.Container = strconv.Itoa(v)
	case string:
		s := v
		if i := strings.LastIndexByte(s, '/'); i >= 0 {
			p.Protocol = strings.ToLower(s[i+1:])
			s = s[:i]
		}
		parts := strings.Split(s, ":")
		switch len(parts) {
		case 1:
			p.Container = parts[0]
		case 2:
			p.Host, p.Container = parts[0], parts[1]
		case 3:
			p.BindAddress, p.Host, p.Container = parts[0], parts[1], parts[2]
		default:
			return p, errors.New("expected [ip:][host:]container[/protocol]")
		}
	case map[string]any:
		p.Container = fmt.Sprint(v["target"])
		if h, ok := v["published"]; ok {
			p.Host = fmt.Sprint(h)
		}
		if pr, ok := v["protocol"].(string); ok {
			p.Protocol = strings.ToLower(pr)
		}
		if ip, ok := v["host_ip"].(string); ok {
			p.BindAddress = ip
		}
	default:
		return p, errors.New("expected a string, a number or a mapping")
	}
	if p.Protocol != "tcp" && p.Protocol != "udp" {
		return p, fmt.Errorf("protocol %q is not tcp or udp", p.Protocol)
	}
	for _, n := range []string{p.Host, p.Container} {
		if n == "" {
			continue
		}
		for _, part := range strings.SplitN(n, "-", 2) {
			if x, err := strconv.Atoi(part); err != nil || x < 1 || x > 65535 {
				return p, fmt.Errorf("%q is not a port number", n)
			}
		}
	}
	if p.Container == "" {
		return p, errors.New("no container port")
	}
	return p, nil
}

// parseVolume reads a short or a long volume of a service.
func parseVolume(sn string, raw any) (VolumeUse, error) {
	v := VolumeUse{Service: sn}
	switch x := raw.(type) {
	case string:
		// {{ volume.x }} contains no colon, so a split on ":" is safe.
		parts := strings.Split(x, ":")
		switch len(parts) {
		case 1:
			return v, errors.New("an anonymous volume is not accepted; name it")
		case 2, 3:
			v.Source, v.Target = parts[0], parts[1]
			if len(parts) == 3 {
				for _, o := range strings.Split(parts[2], ",") {
					switch o {
					case "ro":
						v.ReadOnly = true
					case "rw", "z", "Z", "nocopy", "delegated", "cached", "consistent":
					default:
						return v, fmt.Errorf("the mount option %q is not accepted", o)
					}
				}
			}
		default:
			return v, errors.New("expected source:target[:mode]")
		}
	case map[string]any:
		t, _ := x["type"].(string)
		switch t {
		case "volume", "bind":
		case "tmpfs":
			return VolumeUse{Service: sn, Kind: "tmpfs", Target: fmt.Sprint(x["target"])}, nil
		default:
			return v, fmt.Errorf("the mount type %q is not accepted", t)
		}
		v.Source = fmt.Sprint(x["source"])
		v.Target = fmt.Sprint(x["target"])
		if ro, ok := x["read_only"].(bool); ok {
			v.ReadOnly = ro
		}
		if _, bad := x["bind"]; bad {
			if bm, ok := x["bind"].(map[string]any); ok {
				if _, cp := bm["create_host_path"]; cp {
					return v, errors.New("create_host_path is not accepted")
				}
			}
		}
	default:
		return v, errors.New("expected a string or a mapping")
	}
	if v.Source == "" || v.Source == "<nil>" {
		return v, errors.New("no source")
	}
	if !strings.HasPrefix(v.Target, "/") {
		return v, errors.New("the target must be an absolute path in the container")
	}
	return v, nil
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func stringList(v any) []string {
	var out []string
	for _, x := range asList(v) {
		out = append(out, fmt.Sprint(x))
	}
	return out
}

// envPairs returns the environment of a service as key, value pairs, from
// either of its two forms.
func envPairs(v any) [][2]string {
	var out [][2]string
	switch e := v.(type) {
	case map[string]any:
		for _, k := range sortedKeys(e) {
			val := ""
			if e[k] != nil {
				val = fmt.Sprint(e[k])
			}
			out = append(out, [2]string{k, val})
		}
	case []any:
		for _, x := range e {
			s := fmt.Sprint(x)
			k, val, _ := strings.Cut(s, "=")
			out = append(out, [2]string{k, val})
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func appendUnique(list []string, add ...string) []string {
	out := append([]string{}, list...)
	for _, a := range add {
		found := false
		for _, x := range out {
			if x == a {
				found = true
			}
		}
		if !found {
			out = append(out, a)
		}
	}
	return out
}

// parseSize reads a size such as 1GiB, 512MiB, 1g or 1048576, in bytes. All
// units are binary (1GB means 1GiB), so that what an author writes is what is
// reserved; a fraction is refused, because a hint or a limit is whole bytes.
func parseSize(s string) (int64, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	mult := int64(1)
	for _, u := range []struct {
		suffix string
		mult   int64
	}{
		{"gib", 1 << 30}, {"mib", 1 << 20}, {"kib", 1 << 10},
		{"gb", 1 << 30}, {"mb", 1 << 20}, {"kb", 1 << 10},
		{"g", 1 << 30}, {"m", 1 << 20}, {"k", 1 << 10}, {"b", 1},
	} {
		if strings.HasSuffix(v, u.suffix) {
			v = strings.TrimSpace(strings.TrimSuffix(v, u.suffix))
			mult = u.mult
			break
		}
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 || n > (1<<62)/mult {
		return 0, fmt.Errorf("%q is not a size such as 1GiB or 512MiB", s)
	}
	return n * mult, nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// Render fills in the templates of a manifest with vars (for example
// "volume.config" → the absolute directory) and returns the text Compose
// reads. A template without a value is an error: nothing is left for Compose to
// pass through as text.
func Render(text string, vars map[string]string) (string, error) {
	var missing []string
	out := templateRE.ReplaceAllStringFunc(text, func(m string) string {
		name := templateRE.FindStringSubmatch(m)[1]
		v, ok := vars[name]
		if !ok {
			missing = append(missing, name)
			return m
		}
		return v
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("no value for {{ %s }}", strings.Join(missing, " }}, {{ "))
	}
	return out, nil
}
