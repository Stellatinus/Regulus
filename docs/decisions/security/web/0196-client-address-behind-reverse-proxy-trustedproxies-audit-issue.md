# The client address behind a reverse proxy: `trusted_proxies` (audit issue #196)

- **Status:** decided
- **Issues:** #196
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #998
- **Moved from:** `docs/decisions.md`, "The client address behind a reverse proxy: `trusted_proxies` (audit issue #196)" (#990)

`X-Forwarded-For` and `X-Forwarded-Proto` are believed only when the peer of the connection is listed in `trusted_proxies`; the client is the rightmost entry that is not a trusted proxy. The default is an empty list, so a hub with nothing in front of it ignores both headers, which also closes the old hole where any client could mark its own cookie `Secure` or not. The setting is a list, so it is read from the YAML file and `REGULUS_TRUSTED_PROXIES` but is not in the console settings table (`regulus config set` edits scalars). The `Forwarded` header (RFC 7239) is not read. The agent port is not affected: it has no proxy in front (mutual TLS).
