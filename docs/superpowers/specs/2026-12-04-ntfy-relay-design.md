# Notifications to phones: an integrated ntfy server, per-user access, one topic per app

Status: **design, waiting for the maintainer's approval. No code before it** (AGENTS.md, "New areas start with a design issue"). Date: 2026-12-04. Follows [notifications.md](../../notifications.md), "The relay and ntfy", and replaces its first-version rule that a topic is a secret shown once.

## Intent

Notifications must reach the people who run and share a Regulus installation, on their phones, **without friction and without anybody outside seeing them**. It works like email: the administrator gives the hub a transport once (for email an SMTP account, here an ntfy server), and from then on people receive what they are allowed to receive. Apps and plugins never talk to ntfy: they ask the hub to notify on their own channel.

## Goals

- ntfy as an **app** (Docker, Regulus-Apps), installed from the catalog and **detected by the hub**: the channel form offers "Regulus' ntfy server" and fills in the address and credentials; a server written by hand stays possible.
- **Per-user access.** Every Regulus account can get an ntfy account; each person sees only the topics their Regulus permissions allow. Removing or disabling an account removes the ntfy account. Nothing is readable by anonymous clients.
- **Channels created by the hub, not by hand:** one generic channel for the hub (alerts, failover) and one per app, made when the app is installed.
- **One list in the dashboard** of the channels a logged-in person may receive, with how to subscribe in the phone app (address, user, token, a QR code or `ntfy://` link). Anonymous people see nothing.
- **A publishing door** (#729): an app asks the hub to send a message to its own channel; the hub checks identity, permission, rate and size, and publishes. The app never holds a token.

## Non-goals and anti-goals

- No public topic, ever; no ntfy server open to anonymous reading or writing.
- No second path for the same function: the existing `ntfy` channel kind of `internal/notify` stays the transport for external servers and for alerts.
- Not end-to-end encryption (it needs Regulus' own app, #157/#159); not designed here.
- A person must not need a shell on the server to add a user (the hub does it).

## Facts about ntfy this design relies on (docs.ntfy.sh/config, read 2026-12-04; **version not checked, not run**)

- `auth-default-access: deny-all` makes every topic private; ACL entries give a user `read-write`, `read-only`, `write-only` or `deny` on a topic or a pattern (`*` is the only wildcard); role `admin` reads and writes everything.
- Users, ACLs and tokens can be **provisioned from the configuration** (`auth-users`, `auth-access`, `auth-tokens`, also as `NTFY_*` environment variables) and are reconciled at start; entries removed from the configuration are deleted. So the hub does **not** need the command line: it writes the configuration and restarts the container. A change therefore costs a restart of ntfy (seconds); the alternative, the experimental admin socket, is not relied on.
- A token has the full rights of its user (no scopes); up to 60 per user.
- An iPhone may need `upstream-base-url` (the ntfy.sh relay sees only a message id and a hash of the topic) for prompt delivery.

## Approaches considered

1. **Authentication does the protection; topics have readable names (`regulus-hub`, `regulus-app-<id>`). Chosen.** The hub owns the ntfy configuration (users, ACLs, tokens). Matches the maintainer's reasoning: only created accounts, only behind login.
2. Secret topics as built in #725 (shown once, never listed). Rejected: cannot list channels to choose from, no per-user control, a secret that everybody who subscribes must hold.
3. A plugin that does the whole thing. Rejected for now: a plugin cannot call the hub (#261 is not built) and ntfy is already core.

## Design

**Server.** App `ntfy` (Regulus-Apps) with `auth-default-access: deny-all`, auth file on a volume, and a configuration file owned by the hub. One publisher user (role `user`, `write-only` on `regulus-*`) whose token the hub holds sealed with `secret.key`.

**People.** A Regulus account may be given notifications (a switch in the profile, an administrator can switch it for others). The hub creates the ntfy user with a generated password and one token, keeps both sealed, shows them **to that person only, in their own profile**, with the QR code, and can issue a new token. ACL for that user: `read-only` on each topic they may read. Revoking the Regulus account, or losing the permission, removes the entries.

**Channels.** A table of channels (`id`, `topic`, `title` en/it, `owner`: hub or app id, `required permission`). Rows are created by the hub (generic one at first start; one per app when an app that can notify is installed, removed with it). Topic names are fixed by the hub and are **not secrets**. Who may read which channel: hub channel → permission `alerts.read` (to be checked against the permission list); app channel → the permission to see that app.

**Dashboard.** Settings, Notifications gets two parts: the administrator's (server: "Regulus' ntfy server" detected, or an address by hand; the existing channels) and **"My notifications"**: the channels I may receive, my address, user and token, QR. Subscribing in the phone app stays a step in that app (ntfy ACLs are access, not subscriptions); the page says so.

**Publishing door (#729).** `POST` on the hub from an app (identity as for the other app calls, to be settled with #261): title, text, level. The hub checks that the app owns the channel, the rate and the size, and publishes to ntfy with its publisher token.

**Existing installations.** The app comes from the catalog, so an installation gets it by installing it; the migration for the channels table is additive; nothing outside the executable is added by this change except the app (no `hostsync` step expected, to confirm when building).

## Open

- **How does a phone reach the server away from home?** It needs an HTTPS address (reverse proxy) or a VPN. This is the real source of friction; to settle with the maintainer and with Regulus Access (#152).
- Exact permission names and the app identity for the door (#261).
- ntfy on iOS (upstream relay) and the version of ntfy that has provisioning: to verify on the real image.
- Verification: lines in `docs/verified-systems.md` (Advanced, Complete), M7 `[Test]` issues, entries in `decisions.md` and the glossary, all in the pull requests.

## Order of work (one issue and one pull request each)

1. The `ntfy` app (Regulus-Apps) with deny-all and the hub-owned configuration.
2. Hub: ntfy provisioning, accounts ↔ ntfy users, detection of the server in the channel form.
3. Channels table, creation per app, "My notifications" page.
4. The publishing door (#729).
