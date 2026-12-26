# Promotion flow and `regulus promote` (#105)

- **Status:** decided
- **Issues:** #105, #102
- **Date:** 2026-12-25
- **Principles:** ARCH-3, ARCH-4, SEC-2, SEC-4, SEC-5, SEC-6, NODE-1, NODE-3, NODE-7, UPD-1, UX-1, UX-7, ENG-6

## Context

Turning an enrolled agent into a redundant hub (`T3`) or a new active hub (`T4`), and demoting a hub back to an agent (`T6`, `T8`), needs a controlled user-facing flow across CLI, TUI, and WebGUI (#105, #102).

## Decision

1. **Command surface (`regulus promote`):** One command surface `regulus promote` with subcommands `request`, `status`, `cancel`, `approve`, and `demote` reconciles #102 (`regulus role hub` / `regulus role agent`) and #105.
2. **Mandatory step-up in the first release (SEC-4, SEC-5):** Approving a promotion or demoting a hub requires `hub.promote`, a fresh step-up re-authentication, typed node-name confirmation (`UX-7`), and an audit entry (`SEC-12`). The one-time promotion token proves local console consent on the candidate; it never replaces administrator step-up.
3. **One pending request per group (ENG-6):** At most one promotion request may be pending at a time per group, with a maximum lifetime of 6 hours. The candidate generates a 192-bit token locally, displays it once, and sends only its SHA-256 hash over mTLS (`SEC-6`). Verification uses constant-time comparison and the bounded `auth.Service` failure limiter (10 failures per 15 minutes).
4. **`accept_promotion_autonomously` is local-only (SEC-2, NODE-3):** Off by default (`SEC-1`), changeable only on the node itself (`agent.yaml` / local console), reported to the hub in `Heartbeat.accept_promotion_autonomously`. Even when enabled, promotion still requires `hub.promote`, step-up, typed node-name confirmation, and audit. A compromised hub can promote only nodes that locally opted in.
5. **Hub components via unified root helper (ARCH-3, ARCH-4, UPD-1):** Preparing hub directories on a promoted node uses the named root-helper operation `hub.install_components` (with no package name or path in the request).
6. **Clean start vs data transfer (NODE-7):** Transferring data and configuration is the default; a clean start uses a new CA and group.
7. **Language (UX-1):** The WebGUI is bilingual (English and Italian); the CLI and TUI stay English-only.
