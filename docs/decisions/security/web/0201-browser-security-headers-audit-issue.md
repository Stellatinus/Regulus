# Browser security headers (audit issue #201)

- **Status:** decided
- **Issues:** #201
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #998
- **Moved from:** `docs/decisions.md`, "Browser security headers (audit issue #201)" (#990)

Every response of the hub's HTTP port carries a content security policy that allows only the hub's own origin (plus `data:` images, for the QR code of the two-factor setup), and forbids framing, plugins and a changed `<base>`; also `X-Frame-Options: DENY`, `nosniff` and `Referrer-Policy: no-referrer`. HSTS (one year, no `includeSubDomains`, no `preload`: those can lock a whole domain out and are the operator's call) is sent only when the request came over TLS or the proxy says so in `X-Forwarded-Proto`; a browser ignores HSTS over plain HTTP, so believing that header from anyone is harmless there. Not done: the `__Host-` cookie prefix. It needs `Secure`, so the cookie name would depend on whether the request came over HTTPS (the hub also serves plain HTTP) and every reader would have to try both; `HttpOnly`, `SameSite=Lax` and `Secure` behind HTTPS already cover what it adds for a cookie that is set only by the hub. The CSP was checked in Chromium with the built dashboard (login, live stream, the two-factor QR code): no violation. It was not tried in Firefox or Safari, where `connect-src 'self'` for the WebSocket should behave the same (Safari before 15.4 did not match `ws:` with `'self'`).
