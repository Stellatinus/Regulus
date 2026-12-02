package auth

import (
	"context"
	"net/http"
	"net/netip"
)

// SessionID returns an identifier of the login session of an authenticated
// request: the hash of its cookie, never the cookie itself. It is for the
// features that bind something to one session (the one-time ticket of the
// terminal, internal/hub). It is empty and false for a request without a
// session (an API token, or no login at all).
func SessionID(ctx context.Context) (string, bool) {
	sess, ok := sessionFrom(ctx)
	if !ok || sess.tokenHash == "" {
		return "", false
	}
	return sess.tokenHash, true
}

// IsHTTPS reports whether the client reached the hub over TLS, directly or
// through a trusted reverse proxy that says so (the rule of the session
// cookie's Secure flag).
func (s *Service) IsHTTPS(r *http.Request) bool { return s.isHTTPS(r) }

// FromLoopback reports whether the client is on the hub machine itself: its
// address, as the audit log records it (the peer, or the client a trusted
// proxy reports), is a loopback address.
func (s *Service) FromLoopback(r *http.Request) bool {
	a, err := netip.ParseAddr(s.remoteIP(r))
	return err == nil && a.Unmap().IsLoopback()
}
