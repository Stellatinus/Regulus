// passkey.go is the passkey (WebAuthn) part of Service: registration from the
// Account page, sign-in with a discoverable credential, the policy that makes
// a passkey the way administrators sign in, and the handling of the sign
// counter (a counter that goes backwards is a cloned authenticator). The
// storage is in store_passkey.go, the routes in passkey_http.go; the WebAuthn
// protocol itself is github.com/go-webauthn/webauthn. See docs/authentication.md.

package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

// PasskeyPolicy says who must sign in with a passkey.
type PasskeyPolicy string

// The policies an admin can choose.
const (
	PasskeyOff    PasskeyPolicy = "off"
	PasskeyAdmins PasskeyPolicy = "admins"
)

const passkeyPolicySetting = "passkey_policy"

// Passkey limits.
const (
	// PasskeyCeremonyTTL is how long a registration or sign-in may take.
	PasskeyCeremonyTTL = 5 * time.Minute
	// MaxPasskeysPerUser bounds the passkeys of one account.
	MaxPasskeysPerUser = 20
	maxPasskeyNameLen  = 64
)

// Audit events of passkeys.
const (
	EventPasskeyRegistered   = "passkey_registered"
	EventPasskeyRemoved      = "passkey_removed"
	EventPasskeyLogin        = "passkey_login"
	EventPasskeyLoginFailed  = "passkey_login_failed"
	EventPasskeyClone        = "passkey_clone_detected"
	EventPasskeyPolicyChange = "passkey_policy_changed"
)

// Errors of passkeys.
var (
	ErrPasskeyUnavailable  = errors.New("passkeys are not available: set public_url to the address people use to reach this hub, over HTTPS")
	ErrPasskeyRequired     = errors.New("this account must sign in with a passkey")
	ErrLastPasskey         = errors.New("this is the last passkey of an account that must sign in with one")
	ErrPasskeyNotFound     = errors.New("passkey not found")
	ErrPasskeyCeremony     = errors.New("this request expired or was already used: start again")
	ErrPasskeyVerification = errors.New("the authenticator did not verify the user")
	ErrPasskeyClone        = errors.New("this passkey looks cloned (its counter went backwards): sign-in refused")
	ErrPasskeyFailed       = errors.New("the passkey could not be verified")
)

// Passkey is one credential as the user sees it.
type Passkey struct {
	// ID is the credential id, base64url.
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	CreatedAt      time.Time  `json:"created_at"`
	LastUsedAt     *time.Time `json:"last_used_at"`
	Transports     []string   `json:"transports"`
	BackupEligible bool       `json:"backup_eligible"`
	BackupState    bool       `json:"backup_state"`
}

// PasskeyStatus is the passkey state of the signed-in user.
type PasskeyStatus struct {
	// Available is false when the hub has no public_url (or one without a
	// secure context): the dashboard then hides the feature with an explanation.
	Available bool `json:"available"`
	// Policy is who must sign in with a passkey.
	Policy PasskeyPolicy `json:"policy"`
	// RPID and Origin are what a passkey is tied to (empty when unavailable).
	RPID   string `json:"rp_id,omitempty"`
	Origin string `json:"origin,omitempty"`
	// Passkeys are the user's passkeys, oldest first.
	Passkeys []Passkey `json:"passkeys"`
	// RequiresPasskey is true when the policy makes a passkey the way this
	// user must sign in.
	RequiresPasskey bool `json:"requires_passkey"`
}

// PasskeyCreation is the start of a registration: the options for the
// browser's navigator.credentials.create() and the ceremony that binds them.
type PasskeyCreation struct {
	Ceremony  string                                      `json:"ceremony"`
	PublicKey protocol.PublicKeyCredentialCreationOptions `json:"public_key"`
}

// PasskeyAssertion is the start of a sign-in: the options for
// navigator.credentials.get() and the ceremony that binds them.
type PasskeyAssertion struct {
	Ceremony  string                                     `json:"ceremony"`
	PublicKey protocol.PublicKeyCredentialRequestOptions `json:"public_key"`
}

// WithPublicURL turns passkeys on. origin is the address people use to reach
// the dashboard ("https://hub.example.com") and rpID its host ("hub.example.com").
func WithPublicURL(origin, rpID string) Option {
	return func(s *Service) {
		s.publicURL = strings.TrimSuffix(origin, "/")
		s.passkeyRPID = rpID
	}
}

// PasskeysAvailable reports whether the hub can offer passkeys.
func (s *Service) PasskeysAvailable() bool { return s.wa != nil }

// passkeysAvailableFor reports whether passkeys can work for this request: the
// hub has a public URL and the browser reached the page through it. Another
// host is another origin, and the browser would refuse the ceremony, so the
// feature is hidden there too.
func (s *Service) passkeysAvailableFor(r *http.Request) bool {
	if s.wa == nil {
		return false
	}
	u, err := url.Parse(s.publicURL)
	if err != nil {
		return false
	}
	want := u.Host
	got := r.Host
	// A default port is not part of the origin.
	if u.Scheme == "https" {
		got = strings.TrimSuffix(got, ":443")
	} else {
		got = strings.TrimSuffix(got, ":80")
	}
	return strings.EqualFold(got, want) || strings.EqualFold(got, u.Hostname())
}

// PasskeyPolicy returns who must sign in with a passkey.
func (s *Service) PasskeyPolicy() PasskeyPolicy {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.passkeyPolicy
}

// SetPasskeyPolicy changes who must sign in with a passkey. The caller must
// be an administrator (the HTTP layer checks it) and needs a recent proof of
// the password.
func (s *Service) SetPasskeyPolicy(ctx context.Context, by User, p PasskeyPolicy) error {
	if p != PasskeyOff && p != PasskeyAdmins {
		return inputErr("passkey_policy_invalid", `the passkey policy must be "off" or "admins"`)
	}
	if p != PasskeyOff && s.wa == nil {
		return ErrPasskeyUnavailable
	}
	if err := s.store.putSetting(ctx, passkeyPolicySetting, string(p)); err != nil {
		return err
	}
	s.mu.Lock()
	s.passkeyPolicy = p
	s.mu.Unlock()
	s.audit(ctx, by.Username, EventPasskeyPolicyChange, "", string(p))
	return nil
}

func (s *Service) loadPasskeyPolicy(ctx context.Context) error {
	v, ok, err := s.store.setting(ctx, passkeyPolicySetting)
	if err != nil {
		return fmt.Errorf("read passkey policy: %w", err)
	}
	s.passkeyPolicy = PasskeyOff
	if ok && PasskeyPolicy(v) == PasskeyAdmins {
		s.passkeyPolicy = PasskeyAdmins
	}
	return nil
}

// passkeyRequired is true when the policy makes a passkey the way an account
// that may manage others has to sign in.
func (s *Service) passkeyRequired(ctx context.Context, u User) bool {
	if s.PasskeyPolicy() != PasskeyAdmins {
		return false
	}
	p := s.permsOfUser(ctx, u)
	return p.has(PermUsersManage) || p.has(PermRolesManage)
}

// PasskeyStatus returns the passkey state of the user.
func (s *Service) PasskeyStatus(ctx context.Context, u User) (PasskeyStatus, error) {
	st := PasskeyStatus{
		Available:       s.wa != nil,
		Policy:          s.PasskeyPolicy(),
		RPID:            s.passkeyRPID,
		Origin:          s.publicURL,
		Passkeys:        []Passkey{},
		RequiresPasskey: s.passkeyRequired(ctx, u),
	}
	rows, err := s.store.passkeysOf(ctx, u.ID)
	if err != nil {
		return PasskeyStatus{}, err
	}
	for _, row := range rows {
		st.Passkeys = append(st.Passkeys, passkeyOf(row))
	}
	return st, nil
}

func passkeyOf(row passkeyRow) Passkey {
	p := Passkey{ID: row.id, Name: row.name, CreatedAt: row.createdAt.UTC()}
	if !row.lastUsedAt.IsZero() {
		at := row.lastUsedAt.UTC()
		p.LastUsedAt = &at
	}
	if row.transports != "" {
		p.Transports = strings.Split(row.transports, ",")
	}
	if cred, err := credentialOf(row); err == nil {
		p.BackupEligible = cred.Flags.BackupEligible
		p.BackupState = cred.Flags.BackupState
	}
	return p
}

func credentialOf(row passkeyRow) (webauthn.Credential, error) {
	var cred webauthn.Credential
	if err := json.Unmarshal(row.credential, &cred); err != nil {
		return webauthn.Credential{}, fmt.Errorf("read passkey %s: %w", row.id, err)
	}
	return cred, nil
}

// webauthnUser is a User as the WebAuthn library wants it.
type webauthnUser struct {
	id    int64
	name  string
	creds []webauthn.Credential
}

func (u webauthnUser) WebAuthnID() []byte {
	return []byte(fmt.Sprintf("regulus-user-%d", u.id))
}

func (u webauthnUser) WebAuthnName() string { return u.name }

func (u webauthnUser) WebAuthnDisplayName() string { return u.name }

func (u webauthnUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

// webauthnUserOf builds the library's user from an account and its passkeys.
func (s *Service) webauthnUserOf(ctx context.Context, u User) (webauthnUser, error) {
	rows, err := s.store.passkeysOf(ctx, u.ID)
	if err != nil {
		return webauthnUser{}, err
	}
	wu := webauthnUser{id: u.ID, name: u.Username}
	for _, row := range rows {
		cred, err := credentialOf(row)
		if err != nil {
			s.log.Error("stored passkey is unusable", "user", u.Username, "err", err)
			continue
		}
		wu.creds = append(wu.creds, cred)
	}
	return wu, nil
}

// registrationSelection asks for a discoverable credential (so that the
// account can be chosen without typing a name) with user verification.
var registrationSelection = protocol.AuthenticatorSelection{
	ResidentKey:      protocol.ResidentKeyRequirementPreferred,
	UserVerification: protocol.VerificationRequired,
}

// BeginPasskeyRegistration starts adding a passkey to the user's account.
func (s *Service) BeginPasskeyRegistration(ctx context.Context, u User) (PasskeyCreation, error) {
	if s.wa == nil {
		return PasskeyCreation{}, ErrPasskeyUnavailable
	}
	wu, err := s.webauthnUserOf(ctx, u)
	if err != nil {
		return PasskeyCreation{}, err
	}
	var exclude []protocol.CredentialDescriptor
	for _, cred := range wu.creds {
		exclude = append(exclude, protocol.CredentialDescriptor{
			Type:         protocol.PublicKeyCredentialType,
			CredentialID: cred.ID,
			Transport:    cred.Transport,
		})
	}
	creation, session, err := s.wa.BeginRegistration(wu,
		webauthn.WithExclusions(exclude),
		webauthn.WithAuthenticatorSelection(registrationSelection),
		webauthn.WithConveyancePreference(protocol.PreferNoAttestation))
	if err != nil {
		return PasskeyCreation{}, fmt.Errorf("start passkey registration: %w", err)
	}
	ceremony, err := s.storeCeremony(ctx, "register", u.ID, session)
	if err != nil {
		return PasskeyCreation{}, err
	}
	return PasskeyCreation{Ceremony: ceremony, PublicKey: creation.Response}, nil
}

// FinishPasskeyRegistration stores the credential the authenticator made.
func (s *Service) FinishPasskeyRegistration(ctx context.Context, u User, ceremony, name string, raw []byte) (Passkey, error) {
	if s.wa == nil {
		return Passkey{}, ErrPasskeyUnavailable
	}
	session, err := s.takeCeremony(ctx, ceremony, "register", u.ID)
	if err != nil {
		return Passkey{}, err
	}
	name, err = validatePasskeyName(name)
	if err != nil {
		return Passkey{}, err
	}
	n, err := s.store.countPasskeys(ctx, u.ID)
	if err != nil {
		return Passkey{}, err
	}
	if n >= MaxPasskeysPerUser {
		return Passkey{}, inputErr("passkey_limit", fmt.Sprintf("an account can have at most %d passkeys", MaxPasskeysPerUser), "max", MaxPasskeysPerUser)
	}
	parsed, err := protocol.ParseCredentialCreationResponseBody(bytes.NewReader(raw))
	if err != nil {
		return Passkey{}, ErrPasskeyCeremony
	}
	wu, err := s.webauthnUserOf(ctx, u)
	if err != nil {
		return Passkey{}, err
	}
	cred, err := s.wa.CreateCredential(wu, session, parsed)
	if err != nil {
		return Passkey{}, ErrPasskeyFailed
	}
	if !cred.Flags.UserVerified {
		return Passkey{}, ErrPasskeyVerification
	}
	id := base64.RawURLEncoding.EncodeToString(cred.ID)
	if _, err := s.store.passkeyByID(ctx, id); err == nil {
		return Passkey{}, inputErr("passkey_exists", "this passkey is already registered")
	} else if !errors.Is(err, ErrPasskeyNotFound) {
		return Passkey{}, err
	}
	encoded, err := json.Marshal(cred)
	if err != nil {
		return Passkey{}, err
	}
	row := passkeyRow{
		id:         id,
		userID:     u.ID,
		name:       name,
		credential: encoded,
		signCount:  int64(cred.Authenticator.SignCount),
		transports: transportsOf(cred.Transport),
		createdAt:  s.now(),
	}
	if err := s.store.insertPasskey(ctx, row); err != nil {
		return Passkey{}, err
	}
	s.audit(ctx, u.Username, EventPasskeyRegistered, u.Username, name)
	return passkeyOf(row), nil
}

// RemovePasskey removes one of the user's passkeys. It refuses the last one
// when the policy makes a passkey the way the account must sign in.
func (s *Service) RemovePasskey(ctx context.Context, u User, id string) error {
	row, err := s.store.passkeyByID(ctx, id)
	if errors.Is(err, ErrPasskeyNotFound) || (err == nil && row.userID != u.ID) {
		return ErrPasskeyNotFound
	}
	if err != nil {
		return err
	}
	if s.passkeyRequired(ctx, u) {
		n, err := s.store.countPasskeys(ctx, u.ID)
		if err != nil {
			return err
		}
		if n <= 1 {
			return ErrLastPasskey
		}
	}
	removed, err := s.store.deletePasskey(ctx, u.ID, id)
	if err != nil {
		return err
	}
	if !removed {
		return ErrPasskeyNotFound
	}
	s.audit(ctx, u.Username, EventPasskeyRemoved, u.Username, "")
	return nil
}

func (s *Service) hasPasskey(ctx context.Context, userID int64) bool {
	n, err := s.store.countPasskeys(ctx, userID)
	return err == nil && n > 0
}

// BeginPasskeyLogin starts a sign-in with a passkey. No username is needed:
// the authenticator tells the hub which account it holds.
func (s *Service) BeginPasskeyLogin(ctx context.Context) (PasskeyAssertion, error) {
	if s.wa == nil {
		return PasskeyAssertion{}, ErrPasskeyUnavailable
	}
	assertion, session, err := s.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return PasskeyAssertion{}, fmt.Errorf("start passkey sign-in: %w", err)
	}
	ceremony, err := s.storeCeremony(ctx, "login", 0, session)
	if err != nil {
		return PasskeyAssertion{}, err
	}
	return PasskeyAssertion{Ceremony: ceremony, PublicKey: assertion.Response}, nil
}

// FinishPasskeyLogin completes a sign-in with a passkey and starts a session.
// remote identifies the client for the limit on failed attempts.
func (s *Service) FinishPasskeyLogin(ctx context.Context, remote, ceremony string, raw []byte) (LoginResult, error) {
	att, allowed := s.begin(s.ipKey(remote))
	if !allowed {
		return LoginResult{}, ErrRateLimited
	}
	defer att.abandon()
	if s.wa == nil {
		return LoginResult{}, ErrPasskeyUnavailable
	}
	session, err := s.takeCeremony(ctx, ceremony, "login", 0)
	if err != nil {
		att.failed()
		return LoginResult{}, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBody(bytes.NewReader(raw))
	if err != nil {
		att.failed()
		return LoginResult{}, ErrPasskeyFailed
	}
	id := base64.RawURLEncoding.EncodeToString(parsed.RawID)
	row, err := s.store.passkeyByID(ctx, id)
	if errors.Is(err, ErrPasskeyNotFound) {
		att.failed()
		return LoginResult{}, ErrPasskeyFailed
	}
	if err != nil {
		return LoginResult{}, err
	}
	user, err := s.userByID(ctx, row.userID)
	if err != nil {
		att.failed()
		return LoginResult{}, ErrPasskeyFailed
	}
	if user.Disabled {
		att.failed()
		s.RecordCode(ctx, user.Username, EventLoginFailed, "", "account disabled", CodeAccountDisabled)
		return LoginResult{}, ErrPasskeyFailed
	}
	cred, err := credentialOf(row)
	if err != nil {
		return LoginResult{}, err
	}
	wu := webauthnUser{id: user.ID, name: user.Username, creds: []webauthn.Credential{cred}}
	updated, err := s.wa.ValidateLogin(wu, session, parsed)
	if err != nil {
		att.failed()
		s.audit(ctx, user.Username, EventPasskeyLoginFailed, user.Username, "")
		return LoginResult{}, ErrPasskeyFailed
	}
	if !updated.Flags.UserVerified {
		att.failed()
		return LoginResult{}, ErrPasskeyVerification
	}
	if updated.Authenticator.CloneWarning {
		att.failed()
		s.RecordCode(ctx, user.Username, EventPasskeyClone, user.Username, "sign counter did not advance", CodePasskeyClone)
		s.log.Warn("a passkey sign counter did not advance: the authenticator may be cloned", "user", user.Username, "passkey", row.id)
		return LoginResult{}, ErrPasskeyClone
	}
	encoded, err := json.Marshal(updated)
	if err != nil {
		return LoginResult{}, err
	}
	now := s.now()
	if err := s.store.usePasskey(ctx, row.id, int64(updated.Authenticator.SignCount), encoded, now); err != nil {
		return LoginResult{}, err
	}
	att.succeeded()

	_ = s.store.deleteExpiredSessions(ctx, now)
	token, expires, err := s.newSession(ctx, user.ID, now)
	if err != nil {
		return LoginResult{}, err
	}
	s.audit(ctx, user.Username, EventPasskeyLogin, user.Username, row.name)
	return LoginResult{User: user, Token: token, Expires: expires}, nil
}

func transportsOf(ts []protocol.AuthenticatorTransport) string {
	parts := make([]string, len(ts))
	for i, t := range ts {
		parts[i] = string(t)
	}
	return strings.Join(parts, ",")
}

// storeCeremony keeps the challenge of a ceremony and returns the one-time
// token the client presents with the answer.
func (s *Service) storeCeremony(ctx context.Context, kind string, userID int64, session *webauthn.SessionData) (string, error) {
	token, err := randomToken(32)
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal(session)
	if err != nil {
		return "", err
	}
	now := s.now()
	if err := s.store.putCeremony(ctx, hashToken(token), kind, userID, encoded, now.Add(PasskeyCeremonyTTL), now); err != nil {
		return "", err
	}
	return token, nil
}

// takeCeremony returns the challenge of a ceremony, which is used once.
func (s *Service) takeCeremony(ctx context.Context, token, kind string, userID int64) (webauthn.SessionData, error) {
	if token == "" || len(token) > 128 {
		return webauthn.SessionData{}, ErrPasskeyCeremony
	}
	gotKind, gotUser, encoded, err := s.store.takeCeremony(ctx, hashToken(token), s.now())
	if err != nil {
		return webauthn.SessionData{}, err
	}
	if gotKind != kind || (kind == "register" && gotUser != userID) {
		return webauthn.SessionData{}, ErrPasskeyCeremony
	}
	var session webauthn.SessionData
	if err := json.Unmarshal(encoded, &session); err != nil {
		return webauthn.SessionData{}, ErrPasskeyCeremony
	}
	return session, nil
}

// validatePasskeyName checks the name a user gives to a passkey.
func validatePasskeyName(name string) (string, error) {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	if n == 0 || n > maxPasskeyNameLen {
		return "", inputErr("passkey_name_invalid", fmt.Sprintf("the name must be 1 to %d characters", maxPasskeyNameLen), "max", maxPasskeyNameLen)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", inputErr("passkey_name_invalid", "the name must not have control characters")
		}
	}
	return name, nil
}

// newWebAuthn builds the relying party from the public URL.
func newWebAuthn(origin, rpID string, log *slog.Logger) *webauthn.WebAuthn {
	if origin == "" || rpID == "" {
		return nil
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPID:                   rpID,
		RPDisplayName:          "Regulus",
		RPOrigins:              []string{origin},
		AuthenticatorSelection: registrationSelection,
	})
	if err != nil {
		log.Error("passkeys are off: the public URL cannot be used", "err", err)
		return nil
	}
	return wa
}
