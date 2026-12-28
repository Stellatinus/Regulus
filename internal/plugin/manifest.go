package plugin

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/CodexCircle/Regulus/internal/update"
)

// APIVersion is the plugin API this build of Regulus speaks: the contract in
// proto/regulus/plugin/v1 and the meaning of plugin.yaml. MinAPIVersion is
// the oldest one it still runs. A plugin declares the version it speaks with
// `api`; see docs/versioning.md for when it changes.
const (
	APIVersion    uint32 = 1
	MinAPIVersion uint32 = 1
)

// ManifestName is the file that describes a plugin, at the top of its
// directory.
const ManifestName = "plugin.yaml"

// maxManifest bounds what is read of a manifest.
const maxManifest = 64 << 10

// RoleHub is the only role a plugin component can run in (ECO-2, #1206).
const RoleHub = "hub"

// Kinds of plugin: what it is for (docs/plugins/store.md, "Kinds and
// audiences"). It is a hint for the Store page, never a check on the runtime,
// and adding a kind later is compatible (#464).
const (
	KindManager     = "manager"
	KindIntegration = "integration"
	KindFeature     = "feature"
)

// Audiences of a plugin: who is meant to see it. AudienceAdmin is the default
// when the manifest says nothing, so a plugin is never shown to ordinary users
// by mistake. It is a hint for the dashboard, not a security boundary: what a
// person may do is decided by the permissions the hub checks (#464).
const (
	AudienceAdmin    = "admin"
	AudienceEveryone = "everyone"
)

// Manifest is plugin.yaml. Unknown keys are refused, so that a misspelt key
// is an error rather than a setting silently ignored.
type Manifest struct {
	// ID names the plugin everywhere: its directory, its permissions, its
	// tags (plugin/<id>/vX.Y.Z). Lower-case letters, digits and single
	// hyphens, 2 to 40 characters, starting with a letter.
	ID string `yaml:"id"`
	// Version is the plugin's own release version (SemVer, no "v").
	Version string `yaml:"version"`
	// Name and Description are shown to the administrator.
	Name        string `yaml:"name"`
	Description Text   `yaml:"description"`
	// API is the plugin API version the plugin speaks.
	API uint32 `yaml:"api"`
	// Requires is the range of Regulus versions the plugin works with, for
	// example ">=0.3.0 <0.5.0". Empty means any.
	Requires string `yaml:"requires"`
	// Components are the parts of the plugin; at least one.
	Components Components `yaml:"components"`
	// Permissions are what the plugin asks to be allowed. They become
	// permissions an administrator can give to roles (#61); the plugin gets
	// none of them by itself (regulus-plugins#1).
	Permissions []Permission `yaml:"permissions"`
	// TestOnly marks a fixture of the platform that breaks on purpose (#627). The
	// name must say so, and the store's helper refuses to install it from an
	// index: it is only installed from a directory on a development hub.
	TestOnly bool `yaml:"test_only"`
	// Kind says what the plugin is for: KindManager, KindIntegration or
	// KindFeature. Optional; a hint for the Store page.
	Kind string `yaml:"kind"`
	// Audience says who the plugin is meant for: AudienceAdmin (the default
	// when it is empty) or AudienceEveryone. A hint for the dashboard, never a
	// security boundary.
	Audience string `yaml:"audience"`
	// Provides names the capabilities this plugin offers, each as a name and
	// its major version: mail.send@1 ([Capabilities](capabilities.md)).
	Provides []string `yaml:"provides"`
	// Needs lists the capabilities of other plugins this one uses. The store
	// checks them before installing, updating, removing and starting a plugin;
	// how one plugin calls what another provides is not designed yet (#261).
	Needs []Need `yaml:"needs"`
	// PureHubAllowed declares that this plugin is a core infrastructure module
	// eligible to run on a pure hub when approved by an administrator (#1076).
	PureHubAllowed bool `yaml:"pure_hub_allowed"`
	// MemoryLimit declares the systemd MemoryMax ceiling (e.g. "128M", "1G")
	// enforced when running on a pure hub (#1076).
	MemoryLimit string `yaml:"memory_limit"`
	// Notifications declares the notification categories, optional permission,
	// and host-enforced hourly rate cap for this plugin (#717). It is only
	// validated: the host does not deliver plugin notifications yet.
	Notifications *NotificationsSpec `yaml:"notifications"`
	// NotifyChannel declares the notification channel kind and form fields
	// provided by a plugin that advertises notify.channel@1 (#718).
	NotifyChannel *NotifyChannelSpec `yaml:"notify_channel"`
	// Limits declares optional systemd resource limits for the plugin unit (#1127).
	Limits *LimitsSpec `yaml:"limits"`
	// FolderGrants declares named host folder access requests that an
	// administrator must approve before the plugin starts (#1127).
	FolderGrants []FolderGrant `yaml:"folder_grants"`
}

// LimitsSpec declares optional systemd resource limits for a plugin (#1127).
type LimitsSpec struct {
	MemoryMax string `yaml:"memory_max" json:"memory_max,omitempty"`
	CPUQuota  string `yaml:"cpu_quota" json:"cpu_quota,omitempty"`
	TasksMax  int    `yaml:"tasks_max" json:"tasks_max,omitempty"`
	IOWeight  int    `yaml:"io_weight" json:"io_weight,omitempty"`
}

// FolderGrant declares a named request for read-only or read-write access to
// a host folder (#1127, ECO-4).
type FolderGrant struct {
	Name   string `yaml:"name" json:"name"`
	Path   string `yaml:"path" json:"path"`
	Mode   string `yaml:"mode" json:"mode"` // "ro" or "rw"
	Reason Text   `yaml:"reason" json:"reason"`
}

// NotificationsSpec declares what notifications a plugin may publish through
// the host relay (#717). Limits are always enforced by the host.
type NotificationsSpec struct {
	Permission string   `yaml:"permission"`
	MaxPerHour int      `yaml:"max_per_hour"`
	Categories []string `yaml:"categories"`
}

// NotifyChannelSpec declares a notification channel kind provided by a plugin
// via notify.channel@1 (#718).
type NotifyChannelSpec struct {
	Kind   string               `yaml:"kind"`
	Fields []NotifyChannelField `yaml:"fields"`
}

// NotifyChannelField describes one form field in a plugin-provided channel.
type NotifyChannelField struct {
	Name     string `yaml:"name"`
	Type     string `yaml:"type"` // "string", "url", "bool", "secret"
	Secret   bool   `yaml:"secret"`
	Required bool   `yaml:"required"`
	Label    Text   `yaml:"label"`
}

// Need is one capability a plugin needs from another.
type Need struct {
	// Capability is a name and its major version, such as mail.send@1: the
	// same name with another major is a different capability.
	Capability string `yaml:"capability"`
	// Optional marks a need the plugin works without, with less.
	Optional bool `yaml:"optional"`
}

// Components are the parts a plugin can have.
type Components struct {
	Agent *Program `yaml:"agent"`
	Hub   *Program `yaml:"hub"`
	// UI is a dashboard module (#21). It is validated, never run.
	UI *UIModule `yaml:"ui"`
}

// Program is a component that runs as a process.
type Program struct {
	// Command is the executable, relative to the plugin directory, inside it.
	Command string `yaml:"command"`
	// Args are passed as they are; no shell is involved.
	Args []string `yaml:"args"`
}

// UIModule is a dashboard component.
type UIModule struct {
	// Module is a JavaScript module, relative to the plugin directory. It must
	// be one self-contained file (no imports): see UIShell.
	Module string `yaml:"module"`
	// NodeTab, when set, adds a tab to the node window (#21) that shows this
	// module for the node. A plugin has at most one.
	NodeTab *NodeTab `yaml:"node_tab"`
}

// NodeTab declares a tab of the node window.
type NodeTab struct {
	// ID names the tab: lower-case letters, digits and single hyphens.
	ID string `yaml:"id"`
	// Title is the tab's label, English required and Italian optional (it
	// falls back to English).
	Title TabTitle `yaml:"title"`
	// Permission is the permission of the core that a person must hold to see
	// the tab (for example "inventory.read"). A person without it does not see
	// the tab at all (#629); the hub keeps refusing the page's calls either way.
	// Optional: without it the hub takes the one permission the plugin's bridge
	// operations need, see BridgeNeeds.
	Permission string `yaml:"permission"`
}

// TabTitle is the label of a tab in each language the dashboard speaks.
type TabTitle struct {
	EN string `yaml:"en"`
	IT string `yaml:"it"`
}

// maxTabTitle bounds a tab label, in characters: it sits in a row of tabs.
const maxTabTitle = 24

// Text is a user-facing string in the dashboard languages: English is
// required, Italian is optional and falls back to English. In YAML it accepts
// either a plain string (English) or a map {en, it}.
type Text struct {
	EN string `yaml:"en" json:"en"`
	IT string `yaml:"it,omitempty" json:"it,omitempty"`
}

// For returns the text for lang ("it" -> Italian if present, else English).
func (t Text) For(lang string) string {
	if lang == "it" && strings.TrimSpace(t.IT) != "" {
		return t.IT
	}
	return t.EN
}

// UnmarshalYAML accepts either a plain string (English) or a {en, it} map.
func (t *Text) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		var s string
		if err := value.Decode(&s); err != nil {
			return err
		}
		t.EN = s
		return nil
	}
	if value.Kind != yaml.MappingNode {
		return errors.New("must be a string or a {en, it} map")
	}
	for i := 0; i+1 < len(value.Content); i += 2 {
		k := value.Content[i].Value
		v := value.Content[i+1]
		switch k {
		case "en":
			if err := v.Decode(&t.EN); err != nil {
				return err
			}
		case "it":
			if err := v.Decode(&t.IT); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unknown language %q (expected en or it)", k)
		}
	}
	return nil
}

// Permission is one permission a plugin asks for.
type Permission struct {
	// ID is "<plugin id>.<name>", for example "docker.containers.read".
	ID          string `yaml:"id"`
	Description Text   `yaml:"description"`
}

var (
	idRE   = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	permRE = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$`)
	// capRE is a capability and its major version: lower-case names separated
	// by dots, then @ and the major, starting at 1 (mail.send@1).
	capRE = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][a-z0-9]*)*@[1-9][0-9]*$`)
)

// kinds are the values of `kind`.
var kinds = map[string]bool{KindManager: true, KindIntegration: true, KindFeature: true}

// ErrAgentComponent is why a new manifest is refused when it declares
// components.agent: plugins run on hubs only (ECO-2, #496, #566, #1060).
var ErrAgentComponent = errors.New("components.agent is not supported: plugins run on hubs only, so an agent component would never be started; remove it (use components.hub, components.ui or both)")

// ParseManifest reads and validates the manifest of a NEW plugin: one that is
// being installed, updated to, or checked by an author. It refuses a manifest
// that declares an agent component (ErrAgentComponent). A manifest that is
// already on the machine is read with ParseInstalledManifest instead.
func ParseManifest(r io.Reader) (Manifest, error) {
	m, err := ParseInstalledManifest(r)
	if err != nil {
		return Manifest{}, err
	}
	if err := m.refuseAgentComponent(); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// refuseAgentComponent is the rule for new manifests.
func (m Manifest) refuseAgentComponent() error {
	if m.Components.Agent != nil {
		return ErrAgentComponent
	}
	return nil
}

// Warnings lists what is wrong but tolerated in a manifest that is already
// installed (UPD-4: an old file never stops a program, it is ignored with a
// warning). Today: an agent component, which nothing starts.
func (m Manifest) Warnings() []string {
	if m.Components.Agent != nil {
		return []string{"components.agent is ignored: plugins run on hubs only"}
	}
	return nil
}

// ParseInstalledManifest reads and validates a manifest that is already on the
// machine (an installed or loaded plugin, a repair, a rollback). It accepts
// what older releases accepted, including an agent component, which is ignored
// (see Warnings), so that an installed plugin keeps loading after an update of
// Regulus (UPD-4). New manifests go through ParseManifest.
func ParseInstalledManifest(r io.Reader) (Manifest, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxManifest+1))
	if err != nil {
		return Manifest{}, err
	}
	if len(data) > maxManifest {
		return Manifest{}, fmt.Errorf("%s is larger than %d KiB", ManifestName, maxManifest>>10)
	}
	var m Manifest
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		if errors.Is(err, io.EOF) {
			return Manifest{}, fmt.Errorf("%s is empty", ManifestName)
		}
		return Manifest{}, fmt.Errorf("%s: %w", ManifestName, err)
	}
	if err := m.Validate(); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// Validate reports the first thing wrong with the manifest.
func (m Manifest) Validate() error {
	if len(m.ID) < 2 || len(m.ID) > 40 || !idRE.MatchString(m.ID) {
		return fmt.Errorf("id %q must be 2 to 40 lower-case letters, digits and single hyphens, starting with a letter", m.ID)
	}
	if _, err := update.ParseVersion(m.Version); err != nil || strings.HasPrefix(m.Version, "v") {
		return fmt.Errorf("version %q must be a SemVer version without a leading v, such as 0.1.0", m.Version)
	}
	if strings.TrimSpace(m.Name) == "" {
		return errors.New("name must not be empty")
	}
	if m.TestOnly && !strings.Contains(strings.ToLower(m.Name), "test only") {
		return errors.New(`a test_only plugin must say so in its name ("... (test only)"), so nobody takes it for a real one`)
	}
	if m.API == 0 {
		return errors.New("api must name the plugin API version the plugin speaks (1)")
	}
	if _, err := ParseRange(m.Requires); err != nil {
		return fmt.Errorf("requires: %w", err)
	}
	c := m.Components
	if c.Agent == nil && c.Hub == nil && c.UI == nil {
		return errors.New("components must name at least one of agent, hub and ui")
	}
	if c.Agent != nil {
		if err := checkRelative(c.Agent.Command); err != nil {
			return fmt.Errorf("components.agent.command: %w", err)
		}
	}
	if c.Hub != nil {
		if err := checkRelative(c.Hub.Command); err != nil {
			return fmt.Errorf("components.hub.command: %w", err)
		}
	}
	if c.UI != nil {
		if err := checkRelative(c.UI.Module); err != nil {
			return fmt.Errorf("components.ui.module: %w", err)
		}
		if !strings.HasSuffix(c.UI.Module, ".js") {
			return errors.New("components.ui.module must be a .js module")
		}
		if tab := c.UI.NodeTab; tab != nil {
			if err := tab.validate(); err != nil {
				return fmt.Errorf("components.ui.node_tab: %w", err)
			}
		}
	}
	seen := map[string]bool{}
	for _, p := range m.Permissions {
		if !permRE.MatchString(p.ID) || !strings.HasPrefix(p.ID, m.ID+".") {
			return fmt.Errorf("permission %q must start with the plugin id and a dot (%s.something)", p.ID, m.ID)
		}
		if seen[p.ID] {
			return fmt.Errorf("permission %q is listed twice", p.ID)
		}
		seen[p.ID] = true
		if strings.TrimSpace(p.Description.EN) == "" {
			return fmt.Errorf("permission %q needs an English description: it is what the administrator reads before allowing it", p.ID)
		}
	}
	if m.Kind != "" && !kinds[m.Kind] {
		return fmt.Errorf("kind %q must be one of %s, %s and %s", m.Kind, KindManager, KindIntegration, KindFeature)
	}
	if m.Audience != "" && m.Audience != AudienceAdmin && m.Audience != AudienceEveryone {
		return fmt.Errorf("audience %q must be %s or %s", m.Audience, AudienceAdmin, AudienceEveryone)
	}
	provided := map[string]bool{}
	for _, c := range m.Provides {
		if !capRE.MatchString(c) {
			return fmt.Errorf("provides %q must be a capability and its major version, such as mail.send@1", c)
		}
		if provided[c] {
			return fmt.Errorf("provides %q is listed twice", c)
		}
		provided[c] = true
	}
	needed := map[string]bool{}
	for _, n := range m.Needs {
		if !capRE.MatchString(n.Capability) {
			return fmt.Errorf("needs %q must be a capability and its major version, such as mail.send@1", n.Capability)
		}
		if needed[n.Capability] {
			return fmt.Errorf("needs %q is listed twice", n.Capability)
		}
		needed[n.Capability] = true
		if provided[n.Capability] {
			return fmt.Errorf("needs %q, which this plugin provides itself: it cannot satisfy its own need", n.Capability)
		}
	}
	if m.MemoryLimit != "" && !ValidMemoryLimit(m.MemoryLimit) {
		return fmt.Errorf("memory_limit %q must be a positive size with unit K, M or G (for example 128M)", m.MemoryLimit)
	}
	if m.Notifications != nil {
		if err := m.Notifications.validate(); err != nil {
			return fmt.Errorf("notifications: %w", err)
		}
	}
	if provided["notify.channel@1"] && m.NotifyChannel == nil {
		return errors.New("notify.channel@1 requires notify_channel")
	}
	if m.NotifyChannel != nil {
		if err := m.NotifyChannel.validate(); err != nil {
			return fmt.Errorf("notify_channel: %w", err)
		}
	}
	if m.Limits != nil {
		if err := m.Limits.validate(); err != nil {
			return fmt.Errorf("limits: %w", err)
		}
	}
	seenGrants := map[string]bool{}
	for _, g := range m.FolderGrants {
		if !idRE.MatchString(g.Name) {
			return fmt.Errorf("folder_grants: name %q must be 2 to 40 lower-case letters, digits and hyphens", g.Name)
		}
		if seenGrants[g.Name] {
			return fmt.Errorf("folder_grants: %q is listed twice", g.Name)
		}
		seenGrants[g.Name] = true
		if err := ValidateGrantPath(g.Path); err != nil {
			return fmt.Errorf("folder_grants %q: %w", g.Name, err)
		}
		if g.Mode != "ro" && g.Mode != "rw" {
			return fmt.Errorf("folder_grants %q: mode %q must be ro or rw", g.Name, g.Mode)
		}
		if strings.TrimSpace(g.Reason.EN) == "" {
			return fmt.Errorf("folder_grants %q: reason.en is required", g.Name)
		}
	}
	return nil
}

var cpuQuotaRE = regexp.MustCompile(`^[1-9][0-9]*%$`)

func (l *LimitsSpec) validate() error {
	if l.MemoryMax != "" && !ValidMemoryLimit(l.MemoryMax) {
		return fmt.Errorf("memory_max %q must be a positive size with unit K, M or G (for example 256M)", l.MemoryMax)
	}
	if l.CPUQuota != "" && !cpuQuotaRE.MatchString(l.CPUQuota) {
		return fmt.Errorf("cpu_quota %q must be a positive percentage (for example 100%%)", l.CPUQuota)
	}
	if l.TasksMax < 0 {
		return fmt.Errorf("tasks_max %d must not be negative", l.TasksMax)
	}
	if l.IOWeight < 0 || l.IOWeight > 10000 {
		return fmt.Errorf("io_weight %d must be between 1 and 10000 (or 0 for default)", l.IOWeight)
	}
	return nil
}

func (n *NotifyChannelSpec) validate() error {
	if !idRE.MatchString(n.Kind) {
		return fmt.Errorf("kind %q must be 2 to 40 lowercase letters, digits or hyphens", n.Kind)
	}
	if len(n.Fields) == 0 || len(n.Fields) > 32 {
		return errors.New("fields must have 1 to 32 entries")
	}
	seen := map[string]bool{}
	for _, f := range n.Fields {
		if f.Name == "" || len(f.Name) > 64 {
			return fmt.Errorf("invalid field name %q", f.Name)
		}
		if seen[f.Name] {
			return fmt.Errorf("duplicate field %q", f.Name)
		}
		seen[f.Name] = true
		switch f.Type {
		case "string", "url", "bool", "secret":
		default:
			return fmt.Errorf("field %q has unsupported type %q", f.Name, f.Type)
		}
		if strings.TrimSpace(f.Label.EN) == "" {
			return fmt.Errorf("field %q requires label.en", f.Name)
		}
	}
	return nil
}

const (
	// MaxPluginNotifyPerHour caps what a plugin manifest may request (ENG-6).
	MaxPluginNotifyPerHour = 1000
	// DefaultPluginNotifyPerHour is used when max_per_hour is omitted (0).
	DefaultPluginNotifyPerHour = 60
)

var notifyCategoryRE = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,63}$`)

func (n NotificationsSpec) validate() error {
	if n.Permission != "" && !permRE.MatchString(n.Permission) {
		return fmt.Errorf("permission %q is not a permission id", n.Permission)
	}
	if n.MaxPerHour < 0 || n.MaxPerHour > MaxPluginNotifyPerHour {
		return fmt.Errorf("max_per_hour %d must be between 0 and %d", n.MaxPerHour, MaxPluginNotifyPerHour)
	}
	if len(n.Categories) == 0 {
		return errors.New("categories must list at least one category")
	}
	seen := make(map[string]bool, len(n.Categories))
	for _, cat := range n.Categories {
		if !notifyCategoryRE.MatchString(cat) {
			return fmt.Errorf("category %q must be 1 to 64 lower-case letters, digits, dots, underscores or hyphens", cat)
		}
		if seen[cat] {
			return fmt.Errorf("category %q is listed twice", cat)
		}
		seen[cat] = true
	}
	return nil
}

var memLimitRE = regexp.MustCompile(`^[1-9][0-9]*[KMG]$`)

// ValidMemoryLimit reports whether s is a valid systemd memory ceiling (e.g. "128M", "1G").
func ValidMemoryLimit(s string) bool {
	return memLimitRE.MatchString(s)
}

func (t NodeTab) validate() error {
	if t.Permission != "" && !permRE.MatchString(t.Permission) {
		return fmt.Errorf("permission %q is not a permission id (for example inventory.read)", t.Permission)
	}
	if len(t.ID) < 2 || len(t.ID) > 40 || !idRE.MatchString(t.ID) {
		return fmt.Errorf("id %q must be 2 to 40 lower-case letters, digits and single hyphens, starting with a letter", t.ID)
	}
	if strings.TrimSpace(t.Title.EN) == "" {
		return errors.New("title.en must not be empty")
	}
	for lang, title := range map[string]string{"en": t.Title.EN, "it": t.Title.IT} {
		if utf8.RuneCountInString(title) > maxTabTitle {
			return fmt.Errorf("title.%s is longer than %d characters", lang, maxTabTitle)
		}
		for _, r := range title {
			if unicode.IsControl(r) {
				return fmt.Errorf("title.%s must not contain control characters", lang)
			}
		}
	}
	return nil
}

// TitleFor returns the label in a language, falling back to English.
func (t TabTitle) TitleFor(lang string) string {
	if lang == "it" && strings.TrimSpace(t.IT) != "" {
		return t.IT
	}
	return t.EN
}

// checkRelative accepts a path inside the plugin directory: relative, clean,
// not leaving it. Links are checked again when the plugin starts.
func checkRelative(p string) error {
	switch {
	case p == "":
		return errors.New("must not be empty")
	case strings.HasPrefix(p, "/"):
		return fmt.Errorf("%q must be relative to the plugin directory", p)
	case strings.ContainsRune(p, '\\') || strings.ContainsRune(p, 0):
		return fmt.Errorf("%q is not a plain path", p)
	}
	clean := path.Clean(p)
	if clean != p || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("%q must be a clean path inside the plugin directory", p)
	}
	return nil
}

// Program returns the component of the given role, or nil.
func (m Manifest) Program(role string) *Program {
	if role == RoleHub {
		return m.Components.Hub
	}
	return nil
}

// Compatible says whether this plugin can run on a core of the given version
// speaking the plugin API of this build. A development build of the core
// (not a release version) runs any plugin whose API it speaks.
func (m Manifest) Compatible(coreVersion string) error {
	if m.API < MinAPIVersion || m.API > APIVersion {
		return fmt.Errorf("the plugin speaks plugin API %d; this Regulus speaks %d to %d", m.API, MinAPIVersion, APIVersion)
	}
	v, ok := update.ParseBuildVersion(coreVersion)
	if !ok {
		return nil
	}
	r, err := ParseRange(m.Requires)
	if err != nil {
		return err
	}
	if !r.Contains(v) {
		return fmt.Errorf("the plugin needs Regulus %s, this is %s", m.Requires, v)
	}
	return nil
}

// Range is a set of versions: every constraint must hold.
type Range []constraint

type constraint struct {
	op string
	v  update.Version
}

func sameRelease(a, b update.Version) bool {
	return a.Major == b.Major && a.Minor == b.Minor && a.Patch == b.Patch
}

// ParseRange reads constraints such as ">=0.3.0 <0.5.0" (also separated by
// commas). Operators: >=, >, <=, <, =. Empty means any version. Versions are
// ordered as SemVer, with one exception: "<X.Y.Z" also leaves out the
// pre-releases of X.Y.Z.
func ParseRange(s string) (Range, error) {
	fields := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' })
	var out Range
	for _, f := range fields {
		op := ""
		for _, o := range []string{">=", "<=", ">", "<", "="} {
			if strings.HasPrefix(f, o) {
				op = o
				break
			}
		}
		if op == "" {
			return nil, fmt.Errorf("%q needs an operator: >=, >, <=, < or =", f)
		}
		v, err := update.ParseVersion(strings.TrimPrefix(f, op))
		if err != nil {
			return nil, fmt.Errorf("%q: %w", f, err)
		}
		out = append(out, constraint{op, v})
	}
	return out, nil
}

// Contains reports whether v satisfies every constraint.
func (r Range) Contains(v update.Version) bool {
	for _, c := range r {
		cmp := v.Compare(c.v)
		ok := false
		switch c.op {
		case ">=":
			ok = cmp >= 0
		case ">":
			ok = cmp > 0
		case "<=":
			ok = cmp <= 0
		case "<":
			// "<0.5.0" means "not the 0.5.0 release line": its pre-releases
			// (0.5.0-alpha.1), which SemVer orders before it, are left out
			// too, as a plugin author writing this bound means.
			preOfBound := v.Prerelease() && !c.v.Prerelease() && sameRelease(v, c.v)
			ok = cmp < 0 && !preOfBound
		case "=":
			ok = cmp == 0
		}
		if !ok {
			return false
		}
	}
	return true
}
