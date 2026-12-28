package automation

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const (
	// MaxPackageManifestBytes bounds the size of a store automation.yaml file (ENG-6).
	MaxPackageManifestBytes = 64 << 10
	maxPkgTitle             = 40
	maxPkgDescription       = 200
	maxPkgRequires          = 16
)

// BilingualText holds English and Italian copy for store automation manifests (UX-1).
type BilingualText struct {
	EN string `yaml:"en" json:"en"`
	IT string `yaml:"it" json:"it"`
}

// PackageParameter describes a configurable parameter in a store automation.yaml.
type PackageParameter struct {
	Type        string        `yaml:"type" json:"type"`
	Default     any           `yaml:"default,omitempty" json:"default,omitempty"`
	Description BilingualText `yaml:"description" json:"description"`
}

// PackageRequirement declares a dependency in a store automation.yaml (#803).
type PackageRequirement struct {
	Name    string `yaml:"name,omitempty" json:"name,omitempty"`
	Kind    string `yaml:"kind" json:"kind"`
	ID      string `yaml:"id" json:"id"`
	On      string `yaml:"on,omitempty" json:"on,omitempty"`
	WhenOff string `yaml:"when-off,omitempty" json:"when_off,omitempty"`
}

// PackageTransfer declares a cross-node transfer in a store automation.yaml (#803).
type PackageTransfer struct {
	What string `yaml:"what" json:"what"`
	From string `yaml:"from" json:"from"`
	To   string `yaml:"to" json:"to"`
}

// PackageAction declares an action in a store automation.yaml.
type PackageAction struct {
	Do   string         `yaml:"do" json:"do"`
	With map[string]any `yaml:"with,omitempty" json:"with,omitempty"`
}

// PackagePermission declares a permission requested by a store automation.yaml.
type PackagePermission struct {
	ID          string        `yaml:"id" json:"id"`
	Description BilingualText `yaml:"description" json:"description"`
}

// PackageManifest is the store-package automation.yaml format validated by
// `regulus automation check` (#839, #1056, ECO-1, ARCH-6).
type PackageManifest struct {
	ID          string                      `yaml:"id" json:"id"`
	Version     string                      `yaml:"version" json:"version"`
	Title       BilingualText               `yaml:"title" json:"title"`
	Description BilingualText               `yaml:"description" json:"description"`
	Regulus     string                      `yaml:"regulus" json:"regulus"`
	Parameters  map[string]PackageParameter `yaml:"parameters,omitempty" json:"parameters,omitempty"`
	Trigger     map[string]any              `yaml:"trigger" json:"trigger"`
	Condition   map[string]any              `yaml:"condition,omitempty" json:"condition,omitempty"`
	Requires    []PackageRequirement        `yaml:"requires,omitempty" json:"requires,omitempty"`
	Transfers   []PackageTransfer           `yaml:"transfers,omitempty" json:"transfers,omitempty"`
	Actions     []PackageAction             `yaml:"actions" json:"actions"`
	Permissions []PackagePermission         `yaml:"permissions,omitempty" json:"permissions,omitempty"`
}

var (
	pkgIDRE     = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	pkgPermRE   = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$`)
	pkgActionRE = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$`)
	pkgParamRE  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	pkgParamUse = regexp.MustCompile(`\{\{\s*param\.([a-z0-9_]+)\s*\}\}`)
	pkgAnyTplRE = regexp.MustCompile(`\{\{[^}]*\}\}`)
	pkgOnRE     = regexp.MustCompile(`^(any|docker|role:[a-z][a-z0-9]*(-[a-z0-9]+)*)$`)
	pkgThingRE  = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,62}$`)
	pkgTplOnly  = regexp.MustCompile(`^\{\{\s*param\.([a-z0-9_]+)\s*\}\}$`)
	pkgSemverRE = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)
)

var (
	pkgParamTypes       = []string{"string", "boolean", "number", "schedule", "app-list", "node-list"}
	pkgRequirementKinds = []string{"app", "container", "service", "plugin"}
	pkgWhenOffPolicies  = []string{"start", "keep-state", "fail"}
	pkgTransferKinds    = []string{"file", "result"}
)

// IsPackageManifest reports whether raw YAML looks like a store-package
// automation.yaml (as opposed to a hub runtime Definition).
func IsPackageManifest(data []byte) bool {
	var probe map[string]any
	if err := yaml.Unmarshal(data, &probe); err != nil || probe == nil {
		return false
	}
	if _, ok := probe["title"]; ok {
		return true
	}
	if _, ok := probe["regulus"]; ok {
		return true
	}
	if v, ok := probe["version"]; ok {
		if _, isStr := v.(string); isStr {
			return true
		}
	}
	return false
}

// ParsePackage decodes a store automation.yaml with strict field checking.
func ParsePackage(data []byte) (PackageManifest, error) {
	if len(data) > MaxPackageManifestBytes {
		return PackageManifest{}, fmt.Errorf("automation.yaml is larger than %d KiB", MaxPackageManifestBytes>>10)
	}
	var m PackageManifest
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		if errors.Is(err, io.EOF) {
			return PackageManifest{}, errors.New("automation.yaml is empty")
		}
		return PackageManifest{}, fmt.Errorf("automation.yaml: %w", err)
	}
	return m, nil
}

// ValidatePackage validates a store-package automation.yaml manifest (#839, #1056).
func ValidatePackage(m PackageManifest, raw string) []ValidationError {
	var errs []ValidationError
	add := func(code, field, msg string) {
		errs = append(errs, ValidationError{Code: code, Field: field, Message: msg})
	}

	if len(m.ID) < 2 || len(m.ID) > 40 || !pkgIDRE.MatchString(m.ID) {
		add("invalid_id", "id", fmt.Sprintf("id %q must be 2 to 40 lower-case letters, digits and single hyphens, starting with a letter", m.ID))
	}
	if !pkgSemverRE.MatchString(m.Version) {
		add("invalid_version", "version", fmt.Sprintf("version %q must be a SemVer version without a leading v, such as 0.1.0", m.Version))
	}
	checkPkgText(&errs, "title", m.Title, maxPkgTitle)
	checkPkgText(&errs, "description", m.Description, maxPkgDescription)

	if strings.TrimSpace(m.Regulus) == "" {
		add("missing_regulus_range", "regulus", "regulus must name the Regulus versions the automation works with, such as \">=0.5.0\"")
	} else if err := checkPkgVersionRange(m.Regulus); err != nil {
		add("invalid_regulus_range", "regulus", err.Error())
	}

	for name, p := range m.Parameters {
		field := "parameters." + name
		if !pkgParamRE.MatchString(name) {
			add("invalid_parameter_name", field, fmt.Sprintf("parameter %q must be lower-case letters, digits and underscores", name))
		}
		if !pkgOneOf(p.Type, pkgParamTypes) {
			add("invalid_parameter_type", field+".type", fmt.Sprintf("parameter %q: type must be one of %s", name, strings.Join(pkgParamTypes, ", ")))
		}
		checkPkgText(&errs, field+".description", p.Description, maxPkgDescription)
	}

	if len(m.Trigger) != 1 {
		add("invalid_trigger", "trigger", "trigger must have exactly one key: schedule or event")
	} else {
		for k, v := range m.Trigger {
			if k != "schedule" && k != "event" {
				add("invalid_trigger_key", "trigger."+k, fmt.Sprintf("trigger.%s: a trigger is schedule or event", k))
			} else if s, ok := v.(string); !ok || strings.TrimSpace(s) == "" {
				add("invalid_trigger_value", "trigger."+k, fmt.Sprintf("trigger.%s must be a non-empty string", k))
			}
		}
	}

	if len(m.Actions) == 0 {
		add("missing_actions", "actions", "actions must have at least one action")
	}
	for i, a := range m.Actions {
		if !pkgActionRE.MatchString(a.Do) {
			add("invalid_action", fmt.Sprintf("actions[%d].do", i), fmt.Sprintf("actions[%d].do %q must look like apps.update", i, a.Do))
		}
	}

	validatePkgRequires(&errs, m)

	seenPerm := map[string]bool{}
	for i, p := range m.Permissions {
		field := fmt.Sprintf("permissions[%d]", i)
		if !pkgPermRE.MatchString(p.ID) {
			add("invalid_permission", field+".id", fmt.Sprintf("permission %q must look like apps.update", p.ID))
		}
		if seenPerm[p.ID] {
			add("duplicate_permission", field+".id", fmt.Sprintf("permission %q is listed twice", p.ID))
		}
		seenPerm[p.ID] = true
		checkPkgText(&errs, field+".description", p.Description, maxPkgDescription)
	}

	for _, tpl := range pkgAnyTplRE.FindAllString(raw, -1) {
		sub := pkgParamUse.FindStringSubmatch(tpl)
		if sub == nil {
			add("invalid_template", "template", fmt.Sprintf("%s is not a template Regulus fills in (only {{ param.<name> }})", tpl))
			continue
		}
		if _, ok := m.Parameters[sub[1]]; !ok {
			add("unknown_parameter", "template", fmt.Sprintf("%s refers to a parameter that is not declared", tpl))
		}
	}
	return errs
}

func checkPkgText(errs *[]ValidationError, field string, t BilingualText, max int) {
	if strings.TrimSpace(t.EN) == "" || strings.TrimSpace(t.IT) == "" {
		*errs = append(*errs, ValidationError{
			Code:    "missing_translation",
			Field:   field,
			Message: fmt.Sprintf("%s needs both en and it (the dashboard is bilingual)", field),
		})
		return
	}
	for lang, s := range map[string]string{"en": t.EN, "it": t.IT} {
		if utf8.RuneCountInString(s) > max {
			*errs = append(*errs, ValidationError{
				Code:    "text_too_long",
				Field:   field + "." + lang,
				Message: fmt.Sprintf("%s.%s is longer than %d characters", field, lang, max),
			})
		}
		for _, r := range s {
			if unicode.IsControl(r) {
				*errs = append(*errs, ValidationError{
					Code:    "control_character",
					Field:   field + "." + lang,
					Message: fmt.Sprintf("%s.%s must not contain control characters", field, lang),
				})
				break
			}
		}
	}
}

func checkPkgVersionRange(s string) error {
	parts := strings.Fields(s)
	if len(parts) == 0 {
		return errors.New("empty version range")
	}
	for _, part := range parts {
		var ver string
		for _, op := range []string{">=", "<=", ">", "<", "="} {
			if strings.HasPrefix(part, op) {
				ver = strings.TrimPrefix(part, op)
				break
			}
		}
		if ver == "" {
			return fmt.Errorf("clause %q must start with an operator (>=, <=, >, <, =)", part)
		}
		if !pkgSemverRE.MatchString(ver) {
			// Also accept major.minor or major.minor.patch
			nums := strings.Split(ver, ".")
			if len(nums) != 3 {
				return fmt.Errorf("version %q in range is not valid SemVer", ver)
			}
			for _, n := range nums {
				if _, err := strconv.Atoi(n); err != nil {
					return fmt.Errorf("version %q in range is not valid SemVer", ver)
				}
			}
		}
	}
	return nil
}

func validatePkgRequires(errs *[]ValidationError, m PackageManifest) {
	add := func(code, field, msg string) {
		*errs = append(*errs, ValidationError{Code: code, Field: field, Message: msg})
	}
	if len(m.Requires) > maxPkgRequires {
		add("too_many_requires", "requires", fmt.Sprintf("requires lists %d things, at most %d", len(m.Requires), maxPkgRequires))
		return
	}
	names := map[string]PackageRequirement{}
	seen := map[string]bool{}
	for i, r := range m.Requires {
		at := fmt.Sprintf("requires[%d]", i)
		if !pkgOneOf(r.Kind, pkgRequirementKinds) {
			add("invalid_requirement_kind", at+".kind", fmt.Sprintf("%s.kind %q must be one of %s", at, r.Kind, strings.Join(pkgRequirementKinds, ", ")))
			continue
		}
		if sub := pkgTplOnly.FindStringSubmatch(r.ID); sub != nil {
			p, ok := m.Parameters[sub[1]]
			switch {
			case !ok:
				add("unknown_parameter", at+".id", fmt.Sprintf("%s.id refers to a parameter that is not declared", at))
			case r.Kind == "app" && p.Type != "app-list" && p.Type != "string":
				add("invalid_requirement_param_type", at+".id", fmt.Sprintf("%s.id: an app comes from a parameter of type app-list or string, not %s", at, p.Type))
			case r.Kind != "app" && p.Type != "string":
				add("invalid_requirement_param_type", at+".id", fmt.Sprintf("%s.id: a %s comes from a parameter of type string, not %s", at, r.Kind, p.Type))
			}
		} else {
			ok := false
			switch r.Kind {
			case "app", "plugin":
				ok = len(r.ID) >= 2 && len(r.ID) <= 40 && pkgIDRE.MatchString(r.ID)
			default:
				ok = pkgThingRE.MatchString(r.ID)
			}
			if !ok {
				add("invalid_requirement_id", at+".id", fmt.Sprintf("%s.id %q is not a valid %s id", at, r.ID, r.Kind))
			}
		}
		if r.Kind == "plugin" {
			if r.On != "" {
				add("invalid_requirement_on", at+".on", fmt.Sprintf("%s: a plugin is on the hub, it has no node (remove on)", at))
			}
			if r.WhenOff != "" && r.WhenOff != "fail" {
				add("invalid_when_off", at+".when-off", fmt.Sprintf("%s.when-off: a plugin that is not installed or not enabled can only fail (%q)", at, r.WhenOff))
			}
		} else {
			if r.On != "" && !pkgOnRE.MatchString(r.On) {
				add("invalid_requirement_on", at+".on", fmt.Sprintf("%s.on %q must be any, docker or role:<name>: a kind of node, never an address", at, r.On))
			}
			if r.WhenOff != "" && !pkgOneOf(r.WhenOff, pkgWhenOffPolicies) {
				add("invalid_when_off", at+".when-off", fmt.Sprintf("%s.when-off %q must be one of %s", at, r.WhenOff, strings.Join(pkgWhenOffPolicies, ", ")))
			}
		}
		key := r.Kind + " " + r.ID + " " + r.On
		if seen[key] {
			add("duplicate_requirement", at, fmt.Sprintf("%s repeats %s %s", at, r.Kind, r.ID))
		}
		seen[key] = true
		if r.Name != "" {
			if !pkgParamRE.MatchString(r.Name) {
				add("invalid_requirement_name", at+".name", fmt.Sprintf("%s.name %q must be lower-case letters, digits and underscores", at, r.Name))
			} else if _, dup := names[r.Name]; dup {
				add("duplicate_requirement_name", at+".name", fmt.Sprintf("%s.name %q is used twice", at, r.Name))
			} else {
				names[r.Name] = r
			}
		}
	}
	for i, t := range m.Transfers {
		at := fmt.Sprintf("transfers[%d]", i)
		if !pkgOneOf(t.What, pkgTransferKinds) {
			add("invalid_transfer_what", at+".what", fmt.Sprintf("%s.what %q must be one of %s", at, t.What, strings.Join(pkgTransferKinds, ", ")))
		}
		from, okFrom := names[t.From]
		to, okTo := names[t.To]
		if !okFrom || !okTo {
			add("unknown_transfer_endpoint", at, fmt.Sprintf("%s: from and to must be the name of a requirement (give it a name: in requires)", at))
			continue
		}
		if t.From == t.To {
			add("self_transfer", at, fmt.Sprintf("%s moves something from %s to itself", at, t.From))
		}
		if from.Kind == "plugin" || to.Kind == "plugin" {
			add("plugin_transfer", at, fmt.Sprintf("%s: a plugin is on the hub, nothing is moved to or from it", at))
		}
	}
}

func pkgOneOf(v string, list []string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
