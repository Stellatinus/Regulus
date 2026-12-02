// Package auth implements the hub's local accounts and everything that
// protects the HTTP API: first-run setup of the admin, password hashing,
// login sessions, users, roles and permissions, two-factor authentication
// (TOTP and recovery codes), credential reset, step-up re-authentication and
// the HTTP middleware.
//
// Reading order:
//
//   - service.go: Service, the entry point that the rest of the hub uses.
//   - users.go, roles.go, permissions.go: accounts and what each role may do.
//   - twofactor.go, totp.go: the second factor.
//   - reset.go: administrator-issued reset links.
//   - apitoken.go: API tokens (#406): their storage, the bearer branch of
//     Require, and /api/tokens.
//   - stepup.go: step-up re-authentication, the recent proof of the password
//     that sensitive actions need (RequireStepUp, POST /api/account/reauth).
//   - secret.go, secretbox.go: the key (secret.key in the data directory) that
//     protects the TOTP secrets stored in the database, and SecretBox, the same
//     mechanism for other packages (the SSH keys of the nodes).
//   - connection.go: what a feature that binds something to one login session
//     needs to ask of a request (SessionID, IsHTTPS, FromLoopback).
//   - store*.go: the database access, split by topic. Nothing outside the
//     package touches these tables.
//   - *_http.go, http.go: the routes and the middleware.
//
// The authentication of agents is not here: it is certificate-based and lives
// in packages pki and fleet.
package auth
