package notify

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/storage"
)

// ErrNotFound is the answer for a channel that does not exist.
var ErrNotFound = errors.New("channel not found")

// ErrNameTaken is the answer for a name another channel has.
var ErrNameTaken = errors.New("another channel has that name")

const timeLayout = "2006-01-02T15:04:05.000000000Z"

// Store keeps the channels in the hub database. What is secret (the SMTP
// password, the webhook URL and its signing secret) is encrypted with
// AES-256-GCM under a key derived from the hub secret (secret.key), and is tied
// to its channel, so a value copied into another row does not decrypt. A backup
// that includes secret.key (docs/backup.md) therefore keeps the channels.
type Store struct {
	db   *sql.DB
	aead cipher.AEAD
	now  func() time.Time
}

// NewStore makes the store. secret is the hub secret (auth.LoadOrCreateSecret).
func NewStore(db *sql.DB, secret []byte) (*Store, error) {
	key, err := hkdf.Key(sha256.New, secret, nil, "regulus notify channel secrets v1", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Store{db: db, aead: aead, now: time.Now}, nil
}

// secrets is what is sealed.
type secrets struct {
	Password      string            `json:"password,omitempty"`
	WebhookURL    string            `json:"webhook_url,omitempty"`
	WebhookSecret string            `json:"webhook_secret,omitempty"`
	NtfyTopic     string            `json:"ntfy_topic,omitempty"`
	NtfyToken     string            `json:"ntfy_token,omitempty"`
	TelegramToken string            `json:"telegram_token,omitempty"`
	Plugin        map[string]string `json:"plugin,omitempty"`
}

func aadOf(id int64) []byte { return []byte("notify-channel:" + strconv.FormatInt(id, 10)) }

func (s *Store) seal(v secrets, id int64) (string, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawStdEncoding.EncodeToString(s.aead.Seal(nonce, nonce, plain, aadOf(id))), nil
}

func (s *Store) open(sealed string, id int64) (secrets, error) {
	if sealed == "" {
		return secrets{}, nil
	}
	raw, err := base64.RawStdEncoding.DecodeString(sealed)
	if err != nil || len(raw) < s.aead.NonceSize() {
		return secrets{}, errors.New("the channel's secrets are malformed")
	}
	plain, err := s.aead.Open(nil, raw[:s.aead.NonceSize()], raw[s.aead.NonceSize():], aadOf(id))
	if err != nil {
		return secrets{}, errors.New("the channel's secrets cannot be opened (a different secret.key?)")
	}
	var v secrets
	return v, json.Unmarshal(plain, &v)
}

// NewWebhookSecret makes a signing secret: 32 random bytes in hexadecimal.
func NewWebhookSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func eventsOf(c Channel) string { return strings.Join(c.Events, ",") }

func configOf(c Channel) ([]byte, error) {
	if c.Kind == KindEmail && c.Email != nil {
		return json.Marshal(c.Email)
	}
	if c.Kind == KindTelegram && c.Telegram != nil {
		return json.Marshal(c.Telegram)
	}
	if c.PluginSettings != nil {
		return json.Marshal(c.PluginSettings)
	}
	return []byte("{}"), nil
}

func secretsOf(c Channel) secrets {
	var v secrets
	if c.Email != nil {
		v.Password = c.Email.Password
	}
	if c.Webhook != nil {
		v.WebhookURL, v.WebhookSecret = c.Webhook.URL, c.Webhook.Secret
	}
	if c.Telegram != nil {
		v.TelegramToken = c.Telegram.BotToken
	}
	if len(c.PluginSecrets) > 0 {
		v.Plugin = c.PluginSecrets
	}
	return v
}

// Create stores a new channel and returns it with its id. A webhook without a
// signing secret gets one made here; it is in the returned channel and nowhere else, ever.
func (s *Store) Create(ctx context.Context, c Channel, by string) (Channel, error) {
	if c.Kind == KindWebhook && c.Webhook != nil && c.Webhook.Secret == "" {
		secret, err := NewWebhookSecret()
		if err != nil {
			return Channel{}, err
		}
		w := *c.Webhook
		w.Secret = secret
		c.Webhook = &w
	}
	if err := c.Validate(); err != nil {
		return Channel{}, err
	}
	cfg, err := configOf(c)
	if err != nil {
		return Channel{}, err
	}
	now := s.now().UTC().Format(timeLayout)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Channel{}, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after a commit
	var id int64
	err = tx.QueryRowContext(ctx,
		`INSERT INTO notify_channels (name, kind, enabled, events, language, config, secrets, created_at, updated_at, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, '', ?, ?, ?) RETURNING id`,
		strings.TrimSpace(c.Name), c.Kind, b2i(c.Enabled), eventsOf(c), c.Language, string(cfg), now, now, by).Scan(&id)
	if err != nil {
		return Channel{}, nameError(err)
	}
	sealed, err := s.seal(secretsOf(c), id)
	if err != nil {
		return Channel{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE notify_channels SET secrets = ? WHERE id = ?`, sealed, id); err != nil {
		return Channel{}, err
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: s.now()}, "notify_channels", map[string]any{"id": id}); err != nil {
		return Channel{}, err
	}
	if err := tx.Commit(); err != nil {
		return Channel{}, err
	}
	c.ID, c.Name = id, strings.TrimSpace(c.Name)
	return c, nil
}

// Update replaces a channel. A secret left empty keeps the stored one: an
// administrator who changes the recipients does not retype the password.
func (s *Store) Update(ctx context.Context, c Channel, by string) error {
	old, err := s.Get(ctx, c.ID)
	if err != nil {
		return err
	}
	if old.Kind != c.Kind {
		return invalid("the kind of a channel cannot change")
	}
	switch {
	case c.Email != nil && c.Email.Password == "":
		c.Email.Password, c.PasswordSet = old.Email.Password, old.PasswordSet
	case c.Webhook != nil:
		if c.Webhook.URL == "" {
			c.Webhook.URL, c.URLSet = old.Webhook.URL, old.URLSet
		}
		if c.Webhook.Secret == "" {
			c.Webhook.Secret, c.SecretSet = old.Webhook.Secret, old.SecretSet
		}
	case c.PluginSettings != nil || c.PluginSecrets != nil:
		merged := map[string]string{}
		for k, v := range old.PluginSecrets {
			merged[k] = v
		}
		for k, v := range c.PluginSecrets {
			if v != "" {
				merged[k] = v
			}
		}
		c.PluginSecrets = merged
	}
	if c.Email != nil && c.Email.Password != "" {
		c.PasswordSet = true
	}
	if err := c.Validate(); err != nil {
		return err
	}
	cfg, err := configOf(c)
	if err != nil {
		return err
	}
	sealed, err := s.seal(secretsOf(c), c.ID)
	if err != nil {
		return err
	}
	now := s.now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after a commit
	if _, err := tx.ExecContext(ctx,
		`UPDATE notify_channels SET name = ?, enabled = ?, events = ?, language = ?, config = ?, secrets = ?, verified_at = '', updated_at = ?, updated_by = ? WHERE id = ?`,
		strings.TrimSpace(c.Name), b2i(c.Enabled), eventsOf(c), c.Language, string(cfg), sealed, now.UTC().Format(timeLayout), by, c.ID); err != nil {
		return nameError(err)
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "notify_channels", map[string]any{"id": c.ID}); err != nil {
		return err
	}
	return tx.Commit()
}

// Delete removes a channel.
func (s *Store) Delete(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after a commit
	res, err := tx.ExecContext(ctx, `DELETE FROM notify_channels WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := storage.RecordRowDelete(ctx, tx, storage.RecordOptions{Now: s.now()}, "notify_channels", map[string]any{"id": id}); err != nil {
		return err
	}
	return tx.Commit()
}

// MarkVerified records that a test notification was delivered for channel id (#1346).
func (s *Store) MarkVerified(ctx context.Context, id int64) (time.Time, error) {
	now := s.now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return time.Time{}, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after a commit
	res, err := tx.ExecContext(ctx, `UPDATE notify_channels SET verified_at = ? WHERE id = ?`, now.Format(timeLayout), id)
	if err != nil {
		return time.Time{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return time.Time{}, ErrNotFound
	}
	if err := storage.RecordRowUpsert(ctx, tx, storage.RecordOptions{Now: now}, "notify_channels", map[string]any{"id": id}); err != nil {
		return time.Time{}, err
	}
	if err := tx.Commit(); err != nil {
		return time.Time{}, err
	}
	return now, nil
}

// HasVerifiedExternalChannel reports whether at least one enabled channel has
// passed a test-notification delivery check (#1346).
func (s *Store) HasVerifiedExternalChannel(ctx context.Context) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notify_channels WHERE enabled = 1 AND verified_at != ''`).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

const columns = `id, name, kind, enabled, events, language, config, secrets, verified_at`

type scanner interface{ Scan(...any) error }

func (s *Store) scan(sc scanner) (Channel, error) {
	var (
		c                                  Channel
		enabled                            int64
		events, cfg, sealedStr, verifiedAt string
	)
	if err := sc.Scan(&c.ID, &c.Name, &c.Kind, &enabled, &events, &c.Language, &cfg, &sealedStr, &verifiedAt); err != nil {
		return Channel{}, err
	}
	c.Enabled = enabled != 0
	c.VerifiedAt = verifiedAt
	c.Verified = verifiedAt != ""
	c.Events = strings.Split(events, ",")
	sec, err := s.open(sealedStr, c.ID)
	if err != nil {
		return Channel{}, fmt.Errorf("channel %q: %w", c.Name, err)
	}
	switch c.Kind {
	case KindEmail:
		var e EmailConfig
		if err := json.Unmarshal([]byte(cfg), &e); err != nil {
			return Channel{}, fmt.Errorf("channel %q: %w", c.Name, err)
		}
		e.Password = sec.Password
		c.Email, c.PasswordSet = &e, sec.Password != ""
	case KindWebhook:
		c.Webhook = &WebhookConfig{URL: sec.WebhookURL, Secret: sec.WebhookSecret}
		c.URLSet, c.SecretSet = sec.WebhookURL != "", sec.WebhookSecret != ""
	case KindTelegram:
		var t TelegramConfig
		if err := json.Unmarshal([]byte(cfg), &t); err != nil {
			return Channel{}, fmt.Errorf("channel %q: %w", c.Name, err)
		}
		t.BotToken = sec.TelegramToken
		c.Telegram, c.TokenSet = &t, t.BotToken != ""
	default:
		settings := map[string]any{}
		if cfg != "" && cfg != "{}" {
			if err := json.Unmarshal([]byte(cfg), &settings); err != nil {
				return Channel{}, fmt.Errorf("channel %q: %w", c.Name, err)
			}
		}
		c.PluginSettings = settings
		c.RequiresPlugin = c.Kind
		pluginSecrets := sec.Plugin
		// Migrate legacy built-in ntfy secrets on read (UPD-1, UPD-6, #1232).
		if c.Kind == "ntfy" && len(pluginSecrets) == 0 && (sec.NtfyTopic != "" || sec.NtfyToken != "") {
			pluginSecrets = map[string]string{}
			if sec.NtfyTopic != "" {
				pluginSecrets["topic"] = sec.NtfyTopic
			}
			if sec.NtfyToken != "" {
				pluginSecrets["token"] = sec.NtfyToken
			}
		}
		c.PluginSecrets = pluginSecrets
		for k, v := range pluginSecrets {
			if v != "" {
				c.SecretKeys = append(c.SecretKeys, k)
			}
		}
		slices.Sort(c.SecretKeys)
	}
	return c, nil
}

// Get returns one channel with its secrets, for the code that delivers.
func (s *Store) Get(ctx context.Context, id int64) (Channel, error) {
	c, err := s.scan(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM notify_channels WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Channel{}, ErrNotFound
	}
	return c, err
}

// All returns every channel with its secrets, in the order they were made.
// Only the code that delivers uses it; use List for anything a person sees.
func (s *Store) All(ctx context.Context) ([]Channel, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM notify_channels ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Channel
	for rows.Next() {
		c, err := s.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// List is All without the secrets, for an API: a password, a URL and a signing
// secret are never returned, only whether they are set.
func (s *Store) List(ctx context.Context) ([]Channel, error) {
	all, err := s.All(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].Email != nil {
			e := *all[i].Email
			e.Password = ""
			all[i].Email = &e
		}
		if all[i].Webhook != nil {
			all[i].Webhook = &WebhookConfig{}
		}
		all[i].PluginSecrets = nil
	}
	return all, nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// nameError turns the unique-name violation of either database into
// ErrNameTaken.
func nameError(err error) error {
	if err == nil {
		return nil
	}
	m := strings.ToLower(err.Error())
	if strings.Contains(m, "unique") || strings.Contains(m, "duplicate") {
		return ErrNameTaken
	}
	return err
}
