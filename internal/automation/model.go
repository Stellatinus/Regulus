package automation

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/CodexCircle/Regulus/internal/alerts"
	"gopkg.in/yaml.v3"
)

const (
	// Version1 is the only supported automation model version today.
	Version1 = 1
	// MaxNameLen bounds the human-readable automation name.
	MaxNameLen = 80
	// MaxIDLen bounds the automation identifier.
	MaxIDLen = 64
	// MaxRequires bounds the requirements list on one automation (ENG-6).
	MaxRequires = 32
	// MaxTransfers bounds the cross-node transfers on one automation (ENG-6, #803).
	MaxTransfers = 16
	// MaxTransferBytes caps a single cross-node transfer at 64 MiB (ENG-6, #803).
	MaxTransferBytes = 64 << 20
	// MaxActions bounds the actions list on one automation (ENG-6).
	MaxActions = 32
	// MaxDetailLen bounds the detail message on an action (ENG-6).
	MaxDetailLen = 1024
	// MaxNodeLen bounds every field that names a node (ENG-6).
	MaxNodeLen = 64
	// MaxRefNameLen bounds the name of a required thing or of an app (ENG-6).
	MaxRefNameLen = 128
	// MaxParamLen bounds the parameter of a trigger (ENG-6).
	MaxParamLen = 256
	// MaxDefinitionBytes bounds the raw JSON/YAML input parsed by Parse, and
	// the encoded size of a definition that is saved (ENG-6).
	MaxDefinitionBytes = 64 << 10
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Trigger defines when an automation fires.
type Trigger struct {
	Kind  string `json:"kind" yaml:"kind"`
	Param string `json:"param,omitempty" yaml:"param,omitempty"`
}

// Condition narrows when a fired automation runs.
type Condition struct {
	Kind string `json:"kind" yaml:"kind"`
	From string `json:"from,omitempty" yaml:"from,omitempty"`
	To   string `json:"to,omitempty" yaml:"to,omitempty"`
}

// Requirement declares a dependency on a node that must be running (#803).
type Requirement struct {
	Node    string `json:"node" yaml:"node"`
	Kind    string `json:"kind" yaml:"kind"`
	Name    string `json:"name" yaml:"name"`
	WhenOff string `json:"whenOff" yaml:"whenOff"`
}

// Action is one closed core operation executed by an automation.
type Action struct {
	Kind   string `json:"kind" yaml:"kind"`
	Node   string `json:"node,omitempty" yaml:"node,omitempty"`
	Name   string `json:"name,omitempty" yaml:"name,omitempty"`
	Detail string `json:"detail,omitempty" yaml:"detail,omitempty"`
}

// normalize gives an omitted key its default (UPD-4).
func (d *Definition) normalize() {
	if d.Condition.Kind == "" {
		d.Condition.Kind = "always"
	}
	for i := range d.Requires {
		if d.Requires[i].WhenOff == "" {
			d.Requires[i].WhenOff = "start"
		}
	}
}

// encode is the stored form of a definition: JSON that leaves <, > and & as
// they are, so that what was accepted does not grow sixfold.
func encode(def Definition) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(def); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// Transfer declares a bounded file or result transfer between two nodes
// inside a multi-node automation (#803, ARCH-4, ENG-6).
type Transfer struct {
	From     string `json:"from" yaml:"from"`
	To       string `json:"to" yaml:"to"`
	Path     string `json:"path" yaml:"path"`
	MaxBytes int64  `json:"max_bytes,omitempty" yaml:"max_bytes,omitempty"`
}

// Definition is the version 1 automation model of docs/automations-designer.md.
// Unknown fields are ignored on read (UPD-4).
type Definition struct {
	Version   int           `json:"version" yaml:"version"`
	ID        string        `json:"id" yaml:"id"`
	Name      string        `json:"name" yaml:"name"`
	Enabled   bool          `json:"enabled" yaml:"enabled"`
	Node      string        `json:"node" yaml:"node"`
	Trigger   Trigger       `json:"trigger" yaml:"trigger"`
	Condition Condition     `json:"condition" yaml:"condition"`
	Requires  []Requirement `json:"requires,omitempty" yaml:"requires,omitempty"`
	Transfers []Transfer    `json:"transfers,omitempty" yaml:"transfers,omitempty"`
	Actions   []Action      `json:"actions" yaml:"actions"`
}

// ValidationError is a structured validation failure with a machine code.
type ValidationError struct {
	Code    string `json:"code"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (e ValidationError) Error() string {
	return fmt.Sprintf("%s (%s): %s", e.Field, e.Code, e.Message)
}

// Parse decodes a JSON or YAML automation definition, ignoring unknown keys
// (UPD-4) and enforcing MaxDefinitionBytes (ENG-6).
func Parse(data []byte) (Definition, error) {
	if len(data) == 0 {
		return Definition{}, errors.New("empty automation definition")
	}
	if len(data) > MaxDefinitionBytes {
		return Definition{}, fmt.Errorf("automation definition exceeds %d bytes", MaxDefinitionBytes)
	}
	trimmed := strings.TrimSpace(string(data))
	var def Definition
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal(data, &def); err != nil {
			return Definition{}, fmt.Errorf("parse automation json: %w", err)
		}
		def.normalize()
		return def, nil
	}
	if err := yaml.Unmarshal(data, &def); err != nil {
		return Definition{}, fmt.Errorf("parse automation yaml: %w", err)
	}
	def.normalize()
	return def, nil
}

// Validate checks def against the version 1 rules and returns all violations.
func Validate(def Definition) []ValidationError {
	var errs []ValidationError
	add := func(code, field, msg string) {
		errs = append(errs, ValidationError{Code: code, Field: field, Message: msg})
	}

	if def.Version != Version1 {
		add("invalid_version", "version", "version must be 1")
	}
	if def.ID == "" || len(def.ID) > MaxIDLen || !idPattern.MatchString(def.ID) {
		add("invalid_id", "id", "id must be 1..64 lowercase alphanumeric, '-' or '_' characters")
	}
	if strings.TrimSpace(def.Name) == "" || utf8.RuneCountInString(def.Name) > MaxNameLen {
		add("invalid_name", "name", "name must be 1..80 characters")
	}
	if strings.TrimSpace(def.Node) == "" || len(def.Node) > MaxNodeLen {
		add("invalid_node", "node", "node must be 'all', 'local', or an agent id")
	}

	validateTrigger(def.Trigger, add)
	validateCondition(def.Condition, add)

	if len(def.Requires) > MaxRequires {
		add("too_many_requires", "requires", fmt.Sprintf("at most %d requirements allowed", MaxRequires))
	} else {
		for i, req := range def.Requires {
			pfx := fmt.Sprintf("requires[%d]", i)
			if strings.TrimSpace(req.Node) == "" || len(req.Node) > MaxNodeLen {
				add("invalid_require_node", pfx+".node", "requirement node is required")
			}
			switch req.Kind {
			case "app", "container", "service", "plugin":
			default:
				add("invalid_require_kind", pfx+".kind", "kind must be app, container, service, or plugin")
			}
			if strings.TrimSpace(req.Name) == "" || len(req.Name) > MaxRefNameLen {
				add("invalid_require_name", pfx+".name", "requirement name is required")
			}
			switch req.WhenOff {
			case "start", "keep", "fail":
			default:
				add("invalid_when_off", pfx+".whenOff", "whenOff must be start, keep, or fail")
			}
		}
	}

	if len(def.Transfers) > MaxTransfers {
		add("too_many_transfers", "transfers", fmt.Sprintf("at most %d transfers allowed", MaxTransfers))
	} else {
		for i, tr := range def.Transfers {
			pfx := fmt.Sprintf("transfers[%d]", i)
			if strings.TrimSpace(tr.From) == "" || len(tr.From) > MaxNodeLen {
				add("invalid_transfer_from", pfx+".from", "transfer source node is required")
			}
			if strings.TrimSpace(tr.To) == "" || len(tr.To) > MaxNodeLen {
				add("invalid_transfer_to", pfx+".to", "transfer target node is required")
			}
			if tr.From != "" && tr.From == tr.To {
				add("invalid_transfer_same_node", pfx, "transfer source and target nodes must differ")
			}
			if strings.TrimSpace(tr.Path) == "" || strings.HasPrefix(tr.Path, "/") || strings.Contains(tr.Path, "..") {
				add("invalid_transfer_path", pfx+".path", "transfer path must be a relative path without '..'")
			}
			if tr.MaxBytes < 0 || tr.MaxBytes > MaxTransferBytes {
				add("invalid_transfer_max_bytes", pfx+".max_bytes", fmt.Sprintf("max_bytes must be between 0 and %d", MaxTransferBytes))
			}
		}
	}

	if len(def.Actions) == 0 {
		add("missing_actions", "actions", "at least one action is required")
	} else if len(def.Actions) > MaxActions {
		add("too_many_actions", "actions", fmt.Sprintf("at most %d actions allowed", MaxActions))
	} else {
		for i, act := range def.Actions {
			pfx := fmt.Sprintf("actions[%d]", i)
			if len(act.Detail) > MaxDetailLen {
				add("detail_too_long", pfx+".detail", fmt.Sprintf("detail exceeds %d bytes", MaxDetailLen))
			}
			if len(act.Node) > MaxNodeLen {
				add("invalid_node", pfx+".node", fmt.Sprintf("node exceeds %d bytes", MaxNodeLen))
			}
			if len(act.Name) > MaxRefNameLen {
				add("invalid_name", pfx+".name", fmt.Sprintf("name exceeds %d bytes", MaxRefNameLen))
			}
			switch act.Kind {
			case "notify":
				if strings.TrimSpace(act.Detail) == "" {
					add("missing_detail", pfx+".detail", "notify action requires a detail message")
				}
			case "node.updates":
				if strings.TrimSpace(act.Node) == "" {
					add("missing_node", pfx+".node", "node.updates requires a target node")
				}
			case "app.start", "app.stop":
				if strings.TrimSpace(act.Node) == "" {
					add("missing_node", pfx+".node", act.Kind+" requires a target node")
				}
				if strings.TrimSpace(act.Name) == "" {
					add("missing_name", pfx+".name", act.Kind+" requires an app name")
				}
			case "apps.update":
				if strings.TrimSpace(act.Node) == "" {
					add("missing_node", pfx+".node", "apps.update requires a target node")
				}
			case "apps.prune_images":
				if strings.TrimSpace(act.Node) == "" {
					add("missing_node", pfx+".node", "apps.prune_images requires a target node")
				}
			default:
				add("invalid_action_kind", pfx+".kind", "unsupported action kind")
			}
		}
	}

	if raw, err := encode(def); err == nil && len(raw) > MaxDefinitionBytes {
		add("definition_too_large", "definition", fmt.Sprintf("the encoded definition exceeds %d bytes", MaxDefinitionBytes))
	}

	return errs
}

func validateTrigger(t Trigger, add func(code, field, msg string)) {
	switch t.Kind {
	case "schedule.cron":
		if !validCron5(t.Param) {
			add("invalid_trigger_param", "trigger.param", "schedule.cron requires a 5-field cron expression")
		}
	case "schedule.daily":
		if !validHHMM(t.Param) {
			add("invalid_trigger_param", "trigger.param", "schedule.daily requires HH:MM")
		}
	case "alert.opened", "alert.resolved":
		if t.Param != "any" && !slices.Contains(alerts.Conditions(), alerts.Condition(t.Param)) {
			add("invalid_trigger_param", "trigger.param", "unsupported alert condition")
		}
	case "event.app_update_available":
	case "event.job_finished":
		switch t.Param {
		case "any", "rollout", "apt", "backup":
		default:
			add("invalid_trigger_param", "trigger.param", "event.job_finished param must be any, rollout, apt, or backup")
		}
	default:
		add("invalid_trigger_kind", "trigger.kind", "unsupported trigger kind")
	}
}

func validateCondition(c Condition, add func(code, field, msg string)) {
	switch c.Kind {
	case "", "always", "hubs_only", "node_online":
	case "time_window":
		if !validHHMM(c.From) {
			add("invalid_condition_from", "condition.from", "time_window requires from as HH:MM")
		}
		if !validHHMM(c.To) {
			add("invalid_condition_to", "condition.to", "time_window requires to as HH:MM")
		}
	default:
		add("invalid_condition_kind", "condition.kind", "unsupported condition kind")
	}
}

var hhmmPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func validHHMM(s string) bool { return hhmmPattern.MatchString(s) }

// cronFields are the bounds of minute, hour, day of month, month and day of
// week (0 and 7 are both Sunday).
var cronFields = [5]struct{ min, max int }{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}

// validCron5 accepts five fields, each a list of "*", a number or an ascending
// range; "/step" follows only "*" or a range. Names and macros are not v1.
func validCron5(s string) bool {
	fields := strings.Fields(s)
	if len(s) > MaxParamLen || len(fields) != len(cronFields) {
		return false
	}
	for i, f := range fields {
		lo, hi := cronFields[i].min, cronFields[i].max
		for _, item := range strings.Split(f, ",") {
			base, step, stepped := strings.Cut(item, "/")
			from, to, ranged := strings.Cut(base, "-")
			if base != "*" {
				a, ok := cronNumber(from, lo, hi)
				if !ok {
					return false
				}
				if ranged {
					if _, ok := cronNumber(to, a, hi); !ok {
						return false
					}
				}
			}
			if stepped {
				if base != "*" && !ranged {
					return false
				}
				if _, ok := cronNumber(step, 1, hi); !ok {
					return false
				}
			}
		}
	}
	return true
}

var cronNumberPattern = regexp.MustCompile(`^[0-9]{1,2}$`)

func cronNumber(s string, lo, hi int) (int, bool) {
	if !cronNumberPattern.MatchString(s) {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= lo && n <= hi
}
