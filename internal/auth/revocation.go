package auth

// Revocation says that a login session ended or that the permissions behind
// it may have changed, so a connection that outlives the request (the SSH
// terminal, the live stream) must check again now instead of waiting for its
// next recheck. It carries no secret: only the user, and a reason for the
// audit log and for tests.
type Revocation struct {
	// UserID is the account whose sessions changed; 0 means every account may
	// be affected (a custom role was edited).
	UserID int64
	// Reason names the change: "logout", "session_revoked", "account_disabled",
	// "account_deleted", "password_changed", "password_reset",
	// "two_factor_reset", "role_changed", "permissions_changed".
	Reason string
}

// WithRevocations sets the function told when a login session ends or the
// permissions behind it may have changed. The hub uses it to close the live
// terminals of a user at once (docs/node-access.md). It must not block.
func WithRevocations(f func(Revocation)) Option {
	return func(s *Service) { s.revocations = f }
}

// revoke tells the listener, if any. A nil listener is fine: the tests and the
// tools that use the package without a hub have none.
func (s *Service) revoke(r Revocation) {
	if s.revocations != nil {
		s.revocations(r)
	}
}
