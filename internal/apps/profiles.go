package apps

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// ProfileFormatVersion is the supported regulus_app_profile format (#907).
const ProfileFormatVersion = 1

const maxProfileBytes = 256 << 10 // ENG-6

// Setting types of settings.yaml (Regulus-Apps, docs/app-settings.md).
const (
	SettingString = "string"
	SettingNumber = "number"
	SettingBool   = "bool"
	SettingChoice = "choice"
	SettingPath   = "path"
	SettingSecret = "secret"
)

// Modes of a secret setting. A generated secret is made by Regulus and is
// never asked for.
const (
	SecretGenerated = "generated"
	SecretTyped     = "typed"
	SecretOptional  = "optional"
)

// SettingSpec describes one setting of an app version by setting id, as the
// signed apps index carries it (#907). Fields not used here are ignored.
type SettingSpec struct {
	ID       string           `json:"id" yaml:"id"`
	Type     string           `json:"type" yaml:"type"`
	Default  any              `json:"default,omitempty" yaml:"default,omitempty"`
	Secret   string           `json:"secret,omitempty" yaml:"secret,omitempty"`
	Required bool             `json:"required,omitempty" yaml:"required,omitempty"`
	Validate *SettingValidate `json:"validate,omitempty" yaml:"validate,omitempty"`
	Choices  []ChoiceSpec     `json:"choices,omitempty" yaml:"choices,omitempty"`
	Target   *SettingTarget   `json:"target,omitempty" yaml:"target,omitempty"`
}

// SettingValidate is the validation rule of a setting.
type SettingValidate struct {
	Pattern   string   `json:"pattern,omitempty" yaml:"pattern,omitempty"`
	MaxLength int      `json:"max_length,omitempty" yaml:"max_length,omitempty"`
	Min       *float64 `json:"min,omitempty" yaml:"min,omitempty"`
	Max       *float64 `json:"max,omitempty" yaml:"max,omitempty"`
}

// ChoiceSpec is one value of a choice setting.
type ChoiceSpec struct {
	Value string `json:"value" yaml:"value"`
}

// SettingTarget is where an answer goes; only the host port matters here.
type SettingTarget struct {
	Port *SettingPort `json:"port,omitempty" yaml:"port,omitempty"`
}

// SettingPort is the container port whose host port a setting chooses.
type SettingPort struct {
	Service   string `json:"service" yaml:"service"`
	Container int    `json:"container" yaml:"container"`
}

func (s SettingSpec) isSecret() bool { return s.Type == SettingSecret || s.Secret != "" }

// portable says whether an answer may leave the node it was given on: never a
// secret, a path or a host port (quick-deploy.md), and never a type this
// version does not know (SEC-1).
func (s SettingSpec) portable() bool {
	if s.isSecret() || (s.Target != nil && s.Target.Port != nil) {
		return false
	}
	switch s.Type {
	case SettingString, SettingNumber, SettingBool, SettingChoice:
		return true
	}
	return false
}

func settingsByID(specs []SettingSpec) map[string]SettingSpec {
	m := make(map[string]SettingSpec, len(specs))
	for _, s := range specs {
		m[s.ID] = s
	}
	return m
}

// sameValue compares two answers as their JSON form, so that the same number
// read from YAML (int) and from JSON (float64) is equal.
func sameValue(a, b any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(x, y)
}

// AppProfile is a portable, secret-free, node-free export of an installed
// app's answers keyed by setting id (#907, quick-deploy.md).
type AppProfile struct {
	Format        int            `json:"regulus_app_profile" yaml:"regulus_app_profile"`
	App           string         `json:"app" yaml:"app"`
	AppVersion    string         `json:"app_version" yaml:"app_version"`
	Answers       map[string]any `json:"answers,omitempty" yaml:"answers,omitempty"`
	SecretsToType []string       `json:"secrets_to_type,omitempty" yaml:"secrets_to_type,omitempty"`
}

// DefaultChange records a setting whose default changed between the profile's
// app_version and the target version being installed (#907).
type DefaultChange struct {
	SettingID   string `json:"setting_id"`
	ChosenValue any    `json:"chosen_value"`
	NewDefault  any    `json:"new_default"`
}

// ApplyProfilePlan is the validated result of applying an AppProfile to a
// target app version (#907).
type ApplyProfilePlan struct {
	App                string          `json:"app"`
	TargetVersion      string          `json:"target_version"`
	ResolvedAnswers    map[string]any  `json:"resolved_answers"`
	IgnoredIDs         []string        `json:"ignored_ids,omitempty"`
	AskAgainIDs        []string        `json:"ask_again_ids,omitempty"`
	MissingRequiredIDs []string        `json:"missing_required_ids,omitempty"`
	SecretsToType      []string        `json:"secrets_to_type,omitempty"`
	ChangedDefaults    []DefaultChange `json:"changed_defaults,omitempty"`
}

// ParseProfile parses a profile encoded as either JSON or YAML (#907).
func ParseProfile(data []byte) (AppProfile, error) {
	if len(data) > maxProfileBytes {
		return AppProfile{}, fmt.Errorf("profile exceeds %d bytes", maxProfileBytes)
	}
	var p AppProfile
	if err := yaml.Unmarshal(data, &p); err != nil {
		return AppProfile{}, fmt.Errorf("parse profile: %w", err)
	}
	if p.Format != ProfileFormatVersion {
		return AppProfile{}, fmt.Errorf("unsupported regulus_app_profile format %d (want %d)", p.Format, ProfileFormatVersion)
	}
	if p.App == "" {
		return AppProfile{}, errors.New("profile app is required")
	}
	return p, nil
}

// ExportProfile builds a portable AppProfile from stored install answers by
// setting id (#907). Only answers whose setting is known and portable are
// exported: a secret, a path, a host port, a node detail or an id the specs do
// not describe never leaves (SEC-1, SEC-6).
func ExportProfile(appID, version string, answers map[string]any, secretIDs []string, specs []SettingSpec) AppProfile {
	specByID := settingsByID(specs)
	secretsSet := map[string]bool{}
	for _, id := range secretIDs {
		if id != "" {
			secretsSet[id] = true
		}
	}

	outAnswers := map[string]any{}
	for id, val := range answers {
		sp, known := specByID[id]
		if known && sp.isSecret() {
			secretsSet[id] = true
		}
		if !known || secretsSet[id] || !sp.portable() {
			continue
		}
		if sp.Default != nil && sameValue(sp.Default, val) {
			continue
		}
		outAnswers[id] = val
	}
	secrets := make([]string, 0, len(secretsSet))
	for id := range secretsSet {
		// A new install generates its own.
		if specByID[id].Secret == SecretGenerated {
			continue
		}
		secrets = append(secrets, id)
	}
	sort.Strings(secrets)

	return AppProfile{
		Format:        ProfileFormatVersion,
		App:           appID,
		AppVersion:    version,
		Answers:       outAnswers,
		SecretsToType: secrets,
	}
}

// ApplyProfile validates p against targetSettings of targetVersion (#907).
func ApplyProfile(p AppProfile, targetApp, targetVersion string, targetSettings []SettingSpec, previousSpecs []SettingSpec) (ApplyProfilePlan, error) {
	if p.Format != ProfileFormatVersion {
		return ApplyProfilePlan{}, fmt.Errorf("unsupported profile format %d", p.Format)
	}
	if targetApp != "" && p.App != targetApp {
		return ApplyProfilePlan{}, fmt.Errorf("profile is for app %q, not %q", p.App, targetApp)
	}

	targetByID := settingsByID(targetSettings)
	prevByID := settingsByID(previousSpecs)

	plan := ApplyProfilePlan{
		App:             p.App,
		TargetVersion:   targetVersion,
		ResolvedAnswers: map[string]any{},
	}

	secretsSet := map[string]bool{}
	for _, id := range p.SecretsToType {
		if _, ok := targetByID[id]; ok {
			secretsSet[id] = true
		}
	}

	for id, val := range p.Answers {
		sp, ok := targetByID[id]
		if !ok {
			plan.IgnoredIDs = append(plan.IgnoredIDs, id)
			continue
		}
		if sp.isSecret() {
			// A value of a secret is never taken from a profile.
			secretsSet[id] = true
			continue
		}
		if !sp.portable() || !validSettingValue(sp, val) {
			plan.AskAgainIDs = append(plan.AskAgainIDs, id)
			continue
		}
		plan.ResolvedAnswers[id] = val
	}

	for _, sp := range targetSettings {
		if sp.isSecret() {
			switch {
			case sp.Secret == SecretGenerated:
				delete(secretsSet, sp.ID)
			case sp.Secret == SecretTyped || sp.Required:
				secretsSet[sp.ID] = true
			}
			continue
		}
		// A profile holds only what differed from the default, so a changed
		// default is shown also for a setting it does not name.
		if prev, had := prevByID[sp.ID]; had && !sameValue(prev.Default, sp.Default) {
			chosen, ok := plan.ResolvedAnswers[sp.ID]
			if !ok {
				chosen = prev.Default
			}
			plan.ChangedDefaults = append(plan.ChangedDefaults, DefaultChange{
				SettingID:   sp.ID,
				ChosenValue: chosen,
				NewDefault:  sp.Default,
			})
		}
		if sp.Required {
			if _, ok := plan.ResolvedAnswers[sp.ID]; !ok && sp.Default == nil {
				plan.MissingRequiredIDs = append(plan.MissingRequiredIDs, sp.ID)
			}
		}
	}

	for id := range secretsSet {
		plan.SecretsToType = append(plan.SecretsToType, id)
	}
	sort.Strings(plan.IgnoredIDs)
	sort.Strings(plan.AskAgainIDs)
	sort.Strings(plan.MissingRequiredIDs)
	sort.Strings(plan.SecretsToType)
	sort.Slice(plan.ChangedDefaults, func(i, j int) bool {
		return plan.ChangedDefaults[i].SettingID < plan.ChangedDefaults[j].SettingID
	})
	return plan, nil
}

// validSettingValue checks a value against the type and the rule of its
// setting. An unknown type accepts nothing (SEC-1).
func validSettingValue(sp SettingSpec, val any) bool {
	rule := sp.Validate
	if rule == nil {
		rule = &SettingValidate{}
	}
	switch sp.Type {
	case SettingBool:
		_, ok := val.(bool)
		return ok
	case SettingNumber:
		n, ok := number(val)
		return ok && (rule.Min == nil || n >= *rule.Min) && (rule.Max == nil || n <= *rule.Max)
	case SettingChoice:
		s, ok := val.(string)
		return ok && slices.ContainsFunc(sp.Choices, func(c ChoiceSpec) bool { return c.Value == s })
	case SettingString, SettingPath:
		s, ok := val.(string)
		if !ok || (rule.MaxLength > 0 && utf8.RuneCountInString(s) > rule.MaxLength) {
			return false
		}
		if rule.Pattern == "" {
			return true
		}
		re, err := regexp.Compile(rule.Pattern)
		return err == nil && re.MatchString(s)
	}
	return false
}

func number(val any) (float64, bool) {
	var n float64
	switch v := val.(type) {
	case int:
		n = float64(v)
	case int64:
		n = float64(v)
	case uint64:
		n = float64(v)
	case float64:
		n = v
	default:
		return 0, false
	}
	return n, !math.IsNaN(n) && !math.IsInf(n, 0)
}

// AnswerStore persists per-installation answers keyed by setting id in the
// replicated app_install_answers table (#907, NODE-6).
type AnswerStore struct {
	db  *sql.DB
	now func() time.Time
}

// NewAnswerStore creates an AnswerStore backed by db.
func NewAnswerStore(db *sql.DB) *AnswerStore {
	return &AnswerStore{
		db:  db,
		now: func() time.Time { return time.Now().UTC() },
	}
}

// Save stores answers by setting id for (nodeID, appID) at version. specs are
// the settings of that version. The value of a secret is never stored, only its
// id (SEC-6); an id the specs do not describe, or a value they refuse, stores
// nothing. Errors name ids, never values.
func (s *AnswerStore) Save(ctx context.Context, nodeID, appID, version string, answers map[string]any, specs []SettingSpec) error {
	if s == nil || s.db == nil {
		return errors.New("answer store not configured")
	}
	if nodeID == "" || appID == "" || version == "" {
		return errors.New("node_id, app_id and version are required")
	}
	specByID := settingsByID(specs)
	kept := map[string]any{}
	secretIDs := []string{}
	for id, val := range answers {
		sp, known := specByID[id]
		switch {
		case !known:
			return fmt.Errorf("%s %s has no setting %q", appID, version, id)
		case sp.isSecret():
			secretIDs = append(secretIDs, id)
		case !validSettingValue(sp, val):
			return fmt.Errorf("the answer to setting %q is not valid", id)
		default:
			kept[id] = val
		}
	}
	sort.Strings(secretIDs)
	ansJSON, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	if len(ansJSON) > maxProfileBytes {
		return fmt.Errorf("the answers exceed %d bytes", maxProfileBytes)
	}
	secJSON, err := json.Marshal(secretIDs)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO app_install_answers (node_id, app_id, version, answers_json, secret_ids, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (node_id, app_id) DO UPDATE SET
			version = excluded.version,
			answers_json = excluded.answers_json,
			secret_ids = excluded.secret_ids,
			updated_at = excluded.updated_at
	`, nodeID, appID, version, string(ansJSON), string(secJSON), now.Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if active, err := storage.ShouldRecordReplication(ctx, tx); err != nil {
		return err
	} else if active {
		if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "app_install_answers", map[string]any{
			"node_id": nodeID,
			"app_id":  appID,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Load reads the stored version, answers map, and secret IDs for (nodeID, appID).
func (s *AnswerStore) Load(ctx context.Context, nodeID, appID string) (version string, answers map[string]any, secretIDs []string, ok bool, err error) {
	if s == nil || s.db == nil {
		return "", nil, nil, false, nil
	}
	var ansRaw, secRaw string
	err = s.db.QueryRowContext(ctx, `
		SELECT version, answers_json, secret_ids
		FROM app_install_answers
		WHERE node_id = ? AND app_id = ?
	`, nodeID, appID).Scan(&version, &ansRaw, &secRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, nil, false, nil
	}
	if err != nil {
		return "", nil, nil, false, err
	}
	if err := json.Unmarshal([]byte(ansRaw), &answers); err != nil {
		return "", nil, nil, false, err
	}
	if err := json.Unmarshal([]byte(secRaw), &secretIDs); err != nil {
		return "", nil, nil, false, err
	}
	return version, answers, secretIDs, true, nil
}
