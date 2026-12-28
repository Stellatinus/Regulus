package apps

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/CodexCircle/Regulus/internal/backup"
)

// ExportAppInput describes an installed app's current configuration and defaults.
type ExportAppInput struct {
	ID       string            `json:"id"`
	Source   string            `json:"source,omitempty"`
	Version  string            `json:"version,omitempty"`
	Values   map[string]string `json:"values"`
	Defaults map[string]string `json:"defaults"`
	Secrets  map[string]string `json:"secrets,omitempty"`
}

// ExportedApp stores only configuration values that deviate from defaults, plus
// sealed secrets inside the encrypted bundle (#1348).
type ExportedApp struct {
	ID        string            `json:"id"`
	Source    string            `json:"source,omitempty"`
	Version   string            `json:"version,omitempty"`
	Overrides map[string]string `json:"overrides"`
	Secrets   map[string]string `json:"secrets,omitempty"`
}

// ConfigBundle is the decrypted payload of a Regulus-to-Regulus app export (#1348).
type ConfigBundle struct {
	FormatVersion int           `json:"format_version"`
	CreatedAt     time.Time     `json:"created_at"`
	Apps          []ExportedApp `json:"apps"`
}

// NodeCandidate represents a target node for app import placement.
type NodeCandidate struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Online      bool   `json:"online"`
	DockerReady bool   `json:"docker_ready"`
	PureHub     bool   `json:"pure_hub"`
	FreeDiskMB  uint64 `json:"free_disk_mb"`
	FreeMemMB   uint64 `json:"free_mem_mb"`
}

// AppPlacement is the per-app import plan returned by ImportConfigBundle.
type AppPlacement struct {
	App             ExportedApp `json:"app"`
	SuggestedNodeID string      `json:"suggested_node_id,omitempty"`
	Reason          string      `json:"reason,omitempty"`
}

// ImportPlan describes what will be imported and asks per-app target node.
type ImportPlan struct {
	Bundle     ConfigBundle   `json:"bundle"`
	Placements []AppPlacement `json:"placements"`
}

// ExportConfigBundle exports installed apps storing only configuration values
// that deviate from defaults, encrypted with passphrase (#1348, SEC-6).
func ExportConfigBundle(apps []ExportAppInput, passphrase string, workFactor int) ([]byte, error) {
	if passphrase == "" {
		return nil, errors.New("export passphrase is required")
	}
	bundle := ConfigBundle{
		FormatVersion: 1,
		CreatedAt:     time.Now().UTC(),
		Apps:          make([]ExportedApp, 0, len(apps)),
	}
	for _, a := range apps {
		overrides := map[string]string{}
		for k, v := range a.Values {
			if def, ok := a.Defaults[k]; !ok || def != v {
				overrides[k] = v
			}
		}
		bundle.Apps = append(bundle.Apps, ExportedApp{
			ID:        a.ID,
			Source:    a.Source,
			Version:   a.Version,
			Overrides: overrides,
			Secrets:   a.Secrets,
		})
	}
	plain, err := json.Marshal(bundle)
	if err != nil {
		return nil, err
	}
	return backup.SealWithPassphrase(plain, passphrase, workFactor)
}

// ImportConfigBundle decrypts an exported config bundle and computes per-app
// node placement. When multiple nodes exist, it suggests the best target based
// on capabilities/resources; when only one node exists, suggestion is skipped (#1348).
func ImportConfigBundle(bundleBytes []byte, passphrase string, nodes []NodeCandidate) (ImportPlan, error) {
	plain, err := backup.OpenWithPassphrase(bundleBytes, passphrase)
	if err != nil {
		return ImportPlan{}, fmt.Errorf("decrypt config bundle: %w", err)
	}
	var bundle ConfigBundle
	if err := json.Unmarshal(plain, &bundle); err != nil {
		return ImportPlan{}, fmt.Errorf("parse config bundle: %w", err)
	}

	suggestedID, reason := suggestBestNode(nodes)
	placements := make([]AppPlacement, 0, len(bundle.Apps))
	for _, a := range bundle.Apps {
		p := AppPlacement{App: a}
		if len(nodes) > 1 && suggestedID != "" {
			p.SuggestedNodeID = suggestedID
			p.Reason = reason
		}
		placements = append(placements, p)
	}
	return ImportPlan{Bundle: bundle, Placements: placements}, nil
}

func suggestBestNode(nodes []NodeCandidate) (string, string) {
	if len(nodes) <= 1 {
		return "", ""
	}
	type scored struct {
		n     NodeCandidate
		score uint64
	}
	var eligible []scored
	for _, n := range nodes {
		if n.PureHub || !n.Online || !n.DockerReady {
			continue
		}
		score := n.FreeMemMB*2 + n.FreeDiskMB
		eligible = append(eligible, scored{n: n, score: score})
	}
	if len(eligible) == 0 {
		return "", ""
	}
	sort.Slice(eligible, func(i, j int) bool {
		if eligible[i].score != eligible[j].score {
			return eligible[i].score > eligible[j].score
		}
		return eligible[i].n.ID < eligible[j].n.ID
	})
	best := eligible[0].n
	return best.ID, fmt.Sprintf("docker ready, %d MiB free RAM, %d MiB free disk", best.FreeMemMB, best.FreeDiskMB)
}

// ComposeViolation describes an ECO-3 refusal found in a Portainer/Compose stack
// along with an actionable mapping suggestion (#1348).
type ComposeViolation struct {
	Service    string `json:"service,omitempty"`
	Code       string `json:"code"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion"`
}

// ComposeImportPlan is the guided conversion output for a Portainer/Compose stack (#1348).
type ComposeImportPlan struct {
	OK           bool               `json:"ok"`
	Components   []Component        `json:"components"`
	Fields       []Field            `json:"fields"`
	Notes        []Note             `json:"notes"`
	Violations   []ComposeViolation `json:"violations"`
	ManifestYAML string             `json:"manifest_yaml,omitempty"`
}

// ImportComposeStack reads a Docker/Portainer Compose file using apps.Analyze
// (ARCH-6) and maps volumes, ports, env vars, and secrets into an x-regulus
// manifest skeleton while strictly enforcing ECO-3 (#1348).
func ImportComposeStack(composeYAML, envText string) (ComposeImportPlan, error) {
	analysis, err := Analyze(Input{
		Compose: composeYAML,
		Env:     envText,
	})
	if err != nil {
		return ComposeImportPlan{}, err
	}

	var refusals []Note
	for _, n := range analysis.Notes {
		if n.Level == LevelError {
			refusals = append(refusals, n)
		}
	}

	plan := ComposeImportPlan{
		OK:         len(refusals) == 0,
		Components: analysis.Components,
		Fields:     analysis.Fields,
		Notes:      analysis.Notes,
		Violations: make([]ComposeViolation, 0, len(refusals)),
	}
	for _, r := range refusals {
		plan.Violations = append(plan.Violations, ComposeViolation{
			Service:    r.Service,
			Code:       r.Code,
			Message:    r.Message,
			Suggestion: suggestionForRefusal(r),
		})
	}
	plan.Violations = append(plan.Violations, checkComposeECO3(composeYAML)...)
	plan.OK = len(plan.Violations) == 0

	var b strings.Builder
	b.WriteString("x-regulus:\n  version: 1\n  volumes:\n")
	for _, f := range analysis.Fields {
		if f.Kind == FieldVolume {
			fmt.Fprintf(&b, "    - id: %s\n", f.ID)
		}
	}
	b.WriteString("  ports:\n")
	for _, f := range analysis.Fields {
		if f.Kind == FieldPort {
			fmt.Fprintf(&b, "    - id: %s\n", f.ID)
		}
	}
	b.WriteString("  secrets:\n")
	for _, f := range analysis.Fields {
		if f.PrivateHint {
			fmt.Fprintf(&b, "    - id: %s\n", f.ID)
		}
	}
	if analysis.Template != "" {
		b.WriteString(analysis.Template)
	}
	plan.ManifestYAML = b.String()
	return plan, nil
}

func suggestionForRefusal(n Note) string {
	switch {
	case strings.Contains(n.Code, "privileged"):
		return "Remove `privileged: true`; request only named capabilities if needed (ECO-3)."
	case strings.Contains(n.Code, "host_network") || strings.Contains(n.Message, "network_mode"):
		return "Remove `network_mode: host` and declare ports via `{{ port.<name> }}`."
	case strings.Contains(n.Code, "host_path") || strings.Contains(n.Code, "bind"):
		return "Replace host bind mount with a managed volume `{{ volume.<name> }}`."
	case strings.Contains(n.Code, "build"):
		return "Replace `build:` with a pre-built image pinned by `@sha256:...` digest."
	default:
		return "Adjust this field to comply with Regulus container isolation (ECO-3)."
	}
}

func checkComposeECO3(composeYAML string) []ComposeViolation {
	var doc struct {
		Services map[string]struct {
			Privileged  bool     `yaml:"privileged"`
			NetworkMode string   `yaml:"network_mode"`
			Devices     []any    `yaml:"devices"`
			Build       any      `yaml:"build"`
			Volumes     []string `yaml:"volumes"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(composeYAML), &doc); err != nil {
		return nil
	}
	var out []ComposeViolation
	for svc, s := range doc.Services {
		if s.Privileged {
			out = append(out, ComposeViolation{
				Service:    svc,
				Code:       "eco3_privileged",
				Message:    "privileged containers are forbidden by ECO-3",
				Suggestion: "Remove `privileged: true`; request only named capabilities if needed.",
			})
		}
		if strings.EqualFold(strings.TrimSpace(s.NetworkMode), "host") {
			out = append(out, ComposeViolation{
				Service:    svc,
				Code:       "eco3_host_network",
				Message:    "network_mode: host is forbidden by ECO-3",
				Suggestion: "Remove `network_mode: host` and declare ports via `{{ port.<name> }}`.",
			})
		}
		if len(s.Devices) > 0 {
			out = append(out, ComposeViolation{
				Service:    svc,
				Code:       "eco3_devices",
				Message:    "raw host devices are forbidden by ECO-3",
				Suggestion: "Remove `devices:` and use a named x-regulus hardware request if supported.",
			})
		}
		if s.Build != nil {
			out = append(out, ComposeViolation{
				Service:    svc,
				Code:       "eco3_build",
				Message:    "local Docker builds are forbidden by ECO-3",
				Suggestion: "Replace `build:` with a pre-built image pinned by `@sha256:...` digest.",
			})
		}
		for _, v := range s.Volumes {
			src, _, ok := strings.Cut(v, ":")
			if ok && (strings.HasPrefix(src, "/") || strings.HasPrefix(src, ".")) {
				out = append(out, ComposeViolation{
					Service:    svc,
					Code:       "eco3_host_path",
					Message:    fmt.Sprintf("host bind mount %q is forbidden by ECO-3", src),
					Suggestion: "Replace host bind mount with a managed volume `{{ volume.<name> }}`.",
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Service != out[j].Service {
			return out[i].Service < out[j].Service
		}
		return out[i].Code < out[j].Code
	})
	return out
}
