package apps

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// ProfileFormatVersion is the supported regulus_app_profile format (#907).
const ProfileFormatVersion = 1

const maxProfileBytes = 256 << 10 // ENG-6

// SettingSpec describes one setting of an app version by setting id (#907).
type SettingSpec struct {
	ID            string   `json:"id" yaml:"id"`
	Type          string   `json:"type" yaml:"type"` // string, bool, int, port, path, select, secret
	Default       any      `json:"default,omitempty" yaml:"default,omitempty"`
	Secret        bool     `json:"secret,omitempty" yaml:"secret,omitempty"`
	Required      bool     `json:"required,omitempty" yaml:"required,omitempty"`
	HostPath      bool     `json:"host_path,omitempty" yaml:"host_path,omitempty"`
	AssignedPort  bool     `json:"assigned_port,omitempty" yaml:"assigned_port,omitempty"`
	ValidateRegex string   `json:"validate,omitempty" yaml:"validate,omitempty"`
	Options       []string `json:"options,omitempty" yaml:"options,omitempty"`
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
// setting id, stripping secrets, host paths, node details, and assigned ports (#907).
func ExportProfile(appID, version string, answers map[string]any, secretIDs []string, specs []SettingSpec) AppProfile {
	specByID := make(map[string]SettingSpec, len(specs))
	for _, s := range specs {
		specByID[s.ID] = s
	}
	secretsSet := map[string]bool{}
	for _, id := range secretIDs {
		if id != "" {
			secretsSet[id] = true
		}
	}

	outAnswers := map[string]any{}
	for id, val := range answers {
		sp, known := specByID[id]
		if known {
			if sp.Secret || sp.Type == "secret" {
				secretsSet[id] = true
				continue
			}
			if sp.HostPath || sp.Type == "path" || sp.AssignedPort {
				continue
			}
			if sp.Default != nil && reflect.DeepEqual(sp.Default, val) {
				continue
			}
		}
		outAnswers[id] = val
	}
	secrets := make([]string, 0, len(secretsSet))
	for id := range secretsSet {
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

	targetByID := make(map[string]SettingSpec, len(targetSettings))
	for _, s := range targetSettings {
		targetByID[s.ID] = s
	}
	prevByID := make(map[string]SettingSpec, len(previousSpecs))
	for _, s := range previousSpecs {
		prevByID[s.ID] = s
	}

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
		if sp.Secret || sp.Type == "secret" {
			secretsSet[id] = true
			continue
		}
		if sp.HostPath || sp.Type == "path" || sp.AssignedPort {
			plan.AskAgainIDs = append(plan.AskAgainIDs, id)
			continue
		}
		if !validSettingValue(sp, val) {
			plan.AskAgainIDs = append(plan.AskAgainIDs, id)
			continue
		}
		plan.ResolvedAnswers[id] = val
		if prev, hadPrev := prevByID[id]; hadPrev && !reflect.DeepEqual(prev.Default, sp.Default) {
			plan.ChangedDefaults = append(plan.ChangedDefaults, DefaultChange{
				SettingID:   id,
				ChosenValue: val,
				NewDefault:  sp.Default,
			})
		}
	}

	for _, sp := range targetSettings {
		if sp.Secret || sp.Type == "secret" {
			if sp.Required || secretsSet[sp.ID] {
				secretsSet[sp.ID] = true
			}
			continue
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

func validSettingValue(sp SettingSpec, val any) bool {
	if len(sp.Options) > 0 {
		s := fmt.Sprint(val)
		found := false
		for _, o := range sp.Options {
			if o == s {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if sp.ValidateRegex != "" {
		re, err := regexp.Compile(sp.ValidateRegex)
		if err != nil {
			return false
		}
		if !re.MatchString(fmt.Sprint(val)) {
			return false
		}
	}
	return true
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

// Save stores answers by setting id for (nodeID, appID) at version.
func (s *AnswerStore) Save(ctx context.Context, nodeID, appID, version string, answers map[string]any, secretIDs []string) error {
	if s == nil || s.db == nil {
		return errors.New("answer store not configured")
	}
	if nodeID == "" || appID == "" || version == "" {
		return errors.New("node_id, app_id and version are required")
	}
	if answers == nil {
		answers = map[string]any{}
	}
	if secretIDs == nil {
		secretIDs = []string{}
	}
	ansJSON, err := json.Marshal(answers)
	if err != nil {
		return err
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
