package automation

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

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
	// MaxActions bounds the actions list on one automation (ENG-6).
	MaxActions = 32
	// MaxDetailLen bounds the detail message on an action (ENG-6).
	MaxDetailLen = 1024
	// MaxDefinitionBytes bounds the raw JSON/YAML input parsed by Parse (ENG-6).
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
		return def, nil
	}
	if err := yaml.Unmarshal(data, &def); err != nil {
		return Definition{}, fmt.Errorf("parse automation yaml: %w", err)
	}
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
	if strings.TrimSpace(def.Name) == "" || len(def.Name) > MaxNameLen {
		add("invalid_name", "name", "name must be 1..80 characters")
	}
	if strings.TrimSpace(def.Node) == "" {
		add("invalid_node", "node", "node must be 'all', 'local', or an agent id")
	}

	validateTrigger(def.Trigger, add)
	validateCondition(def.Condition, add)

	if len(def.Requires) > MaxRequires {
		add("too_many_requires", "requires", fmt.Sprintf("at most %d requirements allowed", MaxRequires))
	} else {
		for i, req := range def.Requires {
			pfx := fmt.Sprintf("requires[%d]", i)
			if strings.TrimSpace(req.Node) == "" {
				add("invalid_require_node", pfx+".node", "requirement node is required")
			}
			switch req.Kind {
			case "app", "container", "service", "plugin":
			default:
				add("invalid_require_kind", pfx+".kind", "kind must be app, container, service, or plugin")
			}
			if strings.TrimSpace(req.Name) == "" {
				add("invalid_require_name", pfx+".name", "requirement name is required")
			}
			switch req.WhenOff {
			case "start", "keep", "fail":
			default:
				add("invalid_when_off", pfx+".whenOff", "whenOff must be start, keep, or fail")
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
			default:
				add("invalid_action_kind", pfx+".kind", "unsupported action kind")
			}
		}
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
		switch t.Param {
		case "any", "agent_offline", "disk_full", "memory_high", "cpu_high", "certificate_ending", "update_failed", "hub_lock_lost":
		default:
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

func validHHMM(s string) bool {
	if len(s) != 5 || s[2] != ':' {
		return false
	}
	hh, err1 := strconv.Atoi(s[:2])
	mm, err2 := strconv.Atoi(s[3:])
	return err1 == nil && err2 == nil && hh >= 0 && hh <= 23 && mm >= 0 && mm <= 59
}

func validCron5(s string) bool {
	fields := strings.Fields(s)
	if len(fields) != 5 {
		return false
	}
	for _, f := range fields {
		if f == "" {
			return false
		}
		for i := 0; i < len(f); i++ {
			c := f[i]
			if !((c >= '0' && c <= '9') || c == '*' || c == '/' || c == ',' || c == '-') {
				return false
			}
		}
	}
	return true
}
