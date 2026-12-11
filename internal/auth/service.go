package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/webauthn"
)

const (
	// SessionTTL is how long a login stays valid.
	SessionTTL = 7 * 24 * time.Hour

	minPasswordLen = 10
	maxPasswordLen = 128

	// sessionTouchEvery is how often the last use of a session is recorded.
	sessionTouchEvery = time.Minute

	maxFailures   = 10
	failureWindow = 15 * time.Minute
)

var usernameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,31}$`)

// Service manages accounts and sessions.
type Service struct {
	store store
	log   *slog.Logger
	now   func() time.Time

	// box encrypts the TOTP secrets; nil when the hub has no secret key, which
	// turns two-factor off.
	box *sealer

	// proxies are the reverse proxies whose forwarding headers are believed
	// (see clientIP); empty trusts none.
	proxies []netip.Prefix

	mu               sync.Mutex
	setupToken       string // empty once the first admin exists
	failures         map[string]*failure
	policy           Policy
	policyRoles      []string
	stepUpMaxSeconds int
	// terminalHTTP: the terminal may be opened over plain HTTP (terminal_http.go).
	terminalHTTP bool
	rolePerms    map[string]cachedPerms // permissions per role, cleared when a role changes
	tokens       *tokenState            // what the API tokens keep in memory (apitoken.go)
	revocations  func(Revocation)       // told when a session ends or permissions change

	// passkeys (#50): the relying party, built from public_url, and the
	// policy that makes a passkey the way administrators sign in. wa is nil
	// without a public URL, which turns the feature off.
	wa            *webauthn.WebAuthn
	publicURL     string
	passkeyRPID   string
	passkeyPolicy PasskeyPolicy

	dummyOnce sync.Once
	dummyHash string
}

type failure struct {
	count int
	since time.Time
}

// Option customizes a Service.
type Option func(*Service)

// WithSecret sets the hub secret that protects the TOTP secrets (see
// LoadOrCreateSecret). Without it two-factor authentication is unavailable.
func WithSecret(secret []byte) Option {
	return func(s *Service) {
		if box, err := sealerFor(secret); err == nil {
			s.box = box
		}
	}
}

// WithReadDB gives the service a pool for plain reads (the session check, the
// lists), next to the one it writes with; see storage.HubDB.
func WithReadDB(rd *sql.DB) Option {
	return func(s *Service) { s.store.rd = rd }
}

// WithTrustedProxies sets the reverse proxies whose X-Forwarded-For and
// X-Forwarded-Proto headers the service believes. From any other peer the
// headers are ignored, so a client cannot choose the address the login limit,
// the audit log and the session list record.
func WithTrustedProxies(p []netip.Prefix) Option {
	return func(s *Service) { s.proxies = p }
}

// Freeze stops (true) or allows again (false) the writes that reads make as
// a side effect: the time a session or an API token was last used, and the
// cleanup of expired sessions. The hub freezes them while it copies its
// database to the other backend (#124), so the copy and the source stay
// equal.
func (s *Service) Freeze(on bool) {
	if s.store.frozen != nil {
		s.store.frozen.Store(on)
	}
}

// New returns the service for the hub database. If there is no user yet it
// generates a one-time setup token and logs it: whoever can read the hub log
// can create the first admin, and nobody else.
func New(ctx context.Context, db *sql.DB, log *slog.Logger, opts ...Option) (*Service, error) {
	s := &Service{store: store{db: db, frozen: new(atomic.Bool)}, log: log, now: time.Now, failures: map[string]*failure{}, rolePerms: map[string]cachedPerms{}, stepUpMaxSeconds: int(StepUpWindow.Seconds())}
	for _, opt := range opts {
		opt(s)
	}
	if err := s.loadPolicy(ctx); err != nil {
		return nil, err
	}
	if err := s.loadStepUpMax(ctx); err != nil {
		return nil, err
	}
	if err := s.loadTerminalOverHTTP(ctx); err != nil {
		return nil, err
	}
	if err := s.loadPasskeyPolicy(ctx); err != nil {
		return nil, err
	}
	s.wa = newWebAuthn(s.publicURL, s.passkeyRPID, log)
	n, err := s.store.countUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("count users: %w", err)
	}
	if n == 0 {
		token, err := randomToken(16)
		if err != nil {
			return nil, err
		}
		s.setupToken = token
		log.Warn("no accounts yet: open the dashboard and create the admin with this one-time setup token", "setup_token", token)
	}
	return s, nil
}

// SetupToken returns the pending one-time setup token, or "" when the setup
// was already completed.
func (s *Service) SetupToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setupToken
}

// SetupRequired reports whether the hub has no accounts yet.
func (s *Service) SetupRequired() bool {
	return s.SetupToken() != ""
}

// Setup creates the first admin account, which must present the setup token,
// and logs it in. It returns the session token for the cookie.
func (s *Service) Setup(ctx context.Context, setupToken, username, password string) (User, string, time.Time, error) {
	username = normalizeUsername(username)
	if err := validateCredentials(username, password); err != nil {
		return User{}, "", time.Time{}, err
	}

	s.mu.Lock()
	want := s.setupToken
	s.mu.Unlock()
	if want == "" {
		return User{}, "", time.Time{}, ErrSetupDone
	}
	if subtle.ConstantTimeCompare([]byte(setupToken), []byte(want)) != 1 {
		return User{}, "", time.Time{}, ErrBadSetupToken
	}

	hash, err := HashPassword(password)
	if err != nil {
		return User{}, "", time.Time{}, err
	}
	now := s.now()
	user, err := s.store.createFirstAdmin(ctx, username, hash, now)
	if err != nil {
		return User{}, "", time.Time{}, err
	}
	s.mu.Lock()
	s.setupToken = ""
	s.mu.Unlock()
	s.log.Info("admin account created", "user", user.Username)
	s.RecordCode(ctx, user.Username, EventSetup, user.Username, "first admin", CodeFirstAdmin)

	token, expires, err := s.newSession(ctx, user.ID, now)
	return user, token, expires, err
}

// Login checks the credentials and starts a session. remote identifies the
// client (its IP address) for the limit on failed attempts.
func (s *Service) Login(ctx context.Context, remote, username, password string) (User, string, time.Time, error) {
	att, allowed := s.begin(s.ipKey(remote), s.userKey(username))
	if !allowed {
		return User{}, "", time.Time{}, ErrRateLimited
	}
	defer att.abandon() // an error of the server, or a right password that still needs the second factor, is not a failure
	user, hash, err := s.store.userByName(ctx, normalizeUsername(username))
	known := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return User{}, "", time.Time{}, err
	}
	if !known {
		hash = s.dummy() // spend the same time as for a real user
	}
	ok, verr := VerifyPassword(hash, password)
	if errors.Is(verr, ErrBusy) {
		return User{}, "", time.Time{}, ErrBusy
	}
	if verr != nil {
		s.log.Error("stored password hash is unusable", "user", user.Username, "err", verr)
	}
	if !known || !ok || user.Disabled {
		att.failed()
		if known && ok && user.Disabled {
			s.RecordCode(ctx, usernameForAudit(username), EventLoginFailed, "", "account disabled", CodeAccountDisabled)
		} else {
			s.audit(ctx, usernameForAudit(username), EventLoginFailed, "", "")
		}
		return User{}, "", time.Time{}, ErrInvalidCredentials
	}
	// An administrator who holds a passkey, when the policy makes a passkey the
	// way administrators sign in, cannot use the password.
	if s.passkeyRequired(ctx, user) && s.hasPasskey(ctx, user.ID) {
		att.succeeded()
		s.RecordCode(ctx, user.Username, EventLoginFailed, "", "a passkey is required", CodePasskeyRequired)
		return User{}, "", time.Time{}, ErrPasskeyRequired
	}
	if user.TwoFactor {
		// The password is right but the login is not done. Failures are not
		// cleared yet: a wrong code must keep counting.
		pending, err := s.beginPending(ctx, user.ID)
		if err != nil {
			return User{}, "", time.Time{}, err
		}
		return user, "", time.Time{}, pending
	}
	att.succeeded()

	now := s.now()
	_ = s.store.deleteExpiredSessions(ctx, now) // housekeeping; a failure here must not block the login
	token, expires, err := s.newSession(ctx, user.ID, now)
	if err == nil {
		s.audit(ctx, user.Username, EventLogin, "", "")
	}
	return user, token, expires, err
}

// Authenticate returns the user of a session token.
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	user, _, err := s.authenticate(ctx, token)
	return user, err
}

// authenticate returns the user of a session token and what Require keeps
// about the session.
func (s *Service) authenticate(ctx context.Context, token string) (User, session, error) {
	if token == "" {
		return User{}, session{}, ErrUnauthenticated
	}
	hash := hashToken(token)
	now := s.now()
	user, rec, err := s.store.sessionUser(ctx, hash, now)
	if err != nil {
		return User{}, session{}, err
	}
	// A write, so only when it changes something (once a minute per
	// session): checking a session otherwise only reads, and does not
	// queue behind the writer.
	if now.Sub(rec.lastUsed) >= sessionTouchEvery {
		s.store.touchSession(ctx, hash, now)
	}
	user.Permissions = s.permsOfUser(ctx, user).list()
	return user, session{
		tokenHash:   hash,
		expiresAt:   rec.expiresAt,
		reauthAt:    rec.reauthAt,
		reauthUntil: rec.reauthUntil,
	}, nil
}

// SessionCheck returns a function that tells, at any later time, whether the
// session of this request still exists and its user still holds the
// permission. A connection that outlives the request (a WebSocket) calls it
// now and then, because logging out, disabling the account, a new password or
// a changed role only change the database: nothing reaches the open
// connection by itself. A database error is not a verdict: the check says
// "still allowed", so that a short outage does not cut every live view.
func (s *Service) SessionCheck(r *http.Request, permission string) func(context.Context) bool {
	token := ""
	if c, err := r.Cookie(CookieName); err == nil {
		token = c.Value
	}
	return func(ctx context.Context) bool {
		return s.SessionAllows(ctx, hashToken(token), permission)
	}
}

// SessionAllows reports whether a login session (by its token hash, as
// SessionID returns it) still exists and its user still holds permission. A
// database error is not a verdict: it says "still allowed", so that a short
// outage does not cut every live connection. It is what the revocation events
// use to close a terminal when its session ends or its permission is lost.
func (s *Service) SessionAllows(ctx context.Context, tokenHash, permission string) bool {
	if tokenHash == "" {
		return false
	}
	u, _, err := s.store.sessionUser(ctx, tokenHash, s.now())
	if errors.Is(err, ErrUnauthenticated) {
		return false
	}
	if err != nil {
		return true
	}
	set, _, err := s.permsOfRole(ctx, u.Role)
	if err != nil {
		return true
	}
	u.Permissions = set.list()
	return u.Can(permission) && !s.MustEnroll(ctx, u)
}

// Logout ends the session of the token. An unknown token is not an error.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	hash := hashToken(token)
	// The account is read before the row goes, so that its live terminals can
	// be ended at once; an unknown session has no owner and nothing to end.
	userID, _ := s.store.sessionOwner(ctx, hash)
	if err := s.store.deleteSession(ctx, hash); err != nil {
		return err
	}
	if userID != 0 {
		s.revoke(Revocation{UserID: userID, Reason: "logout"})
	}
	return nil
}

func (s *Service) newSession(ctx context.Context, userID int64, now time.Time) (string, time.Time, error) {
	token, err := randomToken(32)
	if err != nil {
		return "", time.Time{}, err
	}
	expires := now.Add(SessionTTL)
	reauthUntil := s.initialReauthUntil(now, expires)
	if err := s.store.createSession(ctx, hashToken(token), userID, now, expires, reauthUntil, clientFrom(ctx)); err != nil {
		return "", time.Time{}, err
	}
	return token, expires, nil
}

func (s *Service) dummy() string {
	s.dummyOnce.Do(func() { s.dummyHash, _ = HashPassword("not a real password") })
	return s.dummyHash
}

func normalizeUsername(u string) string {
	return strings.ToLower(strings.TrimSpace(u))
}

// inputError is a problem with the username or password chosen by the user.
//
// code and args let the dashboard show the problem in the page's language
// (#354): the code names it, the arguments fill the text ("hub.error.<code>").
type inputError struct {
	msg  string
	code string
	args map[string]any
}

// inputErr makes an inputError; kv are argument name and value pairs.
func inputErr(code, msg string, kv ...any) *inputError {
	e := &inputError{msg: msg, code: code}
	if len(kv) > 0 {
		e.args = map[string]any{}
		for i := 0; i+1 < len(kv); i += 2 {
			e.args[kv[i].(string)] = kv[i+1]
		}
	}
	return e
}

// Code is the code of the problem; Args are the values its text needs.
func (e *inputError) Code() string         { return e.code }
func (e *inputError) Args() map[string]any { return e.args }

func (e *inputError) Error() string { return e.msg }

func validateCredentials(username, password string) error {
	if !usernameRE.MatchString(username) {
		return inputErr("username_invalid", "username must be 3 to 32 characters: letters, digits, dot, dash or underscore, starting with a letter or digit")
	}
	n := utf8.RuneCountInString(password)
	if n < minPasswordLen {
		return inputErr("password_too_short", fmt.Sprintf("password must be at least %d characters", minPasswordLen), "min", minPasswordLen)
	}
	if n > maxPasswordLen {
		return inputErr("password_too_long", fmt.Sprintf("password must be at most %d characters", maxPasswordLen), "max", maxPasswordLen)
	}
	return nil
}

// randomToken returns n random bytes, base64url encoded.
func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
