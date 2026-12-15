# The out-of-band channel: notifying the administrator and the manual override (#112)

- **Status:** proposed (revised after the maintainer rejected the first proposal; waits for the maintainer's agreement before any code, ENG-3)
- **Issues:** #112
- **Date:** 2026-12-15
- **Principles:** SEC-1, SEC-3, SEC-4, SEC-5, SEC-6, SEC-12, SEC-13, ARCH-5, ARCH-6, NODE-2, NODE-6, UX-1, UX-2, ENG-3, ENG-6, ENG-7

The maintainer **rejected the first proposal** on 2026-12-14 (comment on #112, "different direction") and chose: the first providers are **SMTP email and a Telegram bot** (a generic webhook and a self-hostable provider, ntfy or Matrix, are deferred); an incoming override command is secured by **a sender allowlist plus the administrator's TOTP** (or a one-time code bound to the command and the term); alert storms are limited by **deduplication per event and term, exponential backoff and a periodic digest**; and, as a note, **consider an external uptime service such as Pulsetic or UptimeRobot as the default**, instead of building and configuring an uptime system of Regulus. This file is the revised design. One point of it is **a question for the maintainer** because it would contradict two principles (section 6); everything else follows the direction given. No implementation issues are opened yet: the maintainer asked to revise the design first. Guide: [hub-redundancy.md, section 10](../../../hub-redundancy.md#10-out-of-band-channel-112).

## What exists today (read from the code and `docs/alerts.md`)

- `internal/notify` already sends through **email (SMTP, STARTTLS or TLS)**, **signed webhooks** and **ntfy**, with secrets sealed under a key derived from `secret.key`, a bounded queue, retries and a timeout per attempt. Its package comment says that #112 will use the same transports, and a channel lists the **kinds of event** it takes (`alerts` today, `failover` later).
- **There is no Telegram transport, and nothing receives a message from outside**: the notify package only sends.
- A TOTP code is checked with replay protection (a step is accepted once, `internal/auth`), and a TOTP secret is sealed in `user_totp`.
- `docs/alerts.md` already says that a single hub's liveness is watched best by **an external check of `/healthz`**, by any uptime monitor.

## 1. Purposes

1. **Notify the administrator** of: a failover, a refused activation (no majority, a tie), a hub returned, replication lag too high, a promotion request waiting or about to expire, a certificate or delegation about to expire, the group marked unstable, a hub fenced.
2. **A manual override** that works when the dashboard cannot be reached: force the redundant hub to become active, confirm or refuse a failback, cancel a promotion, fence a hub.
3. ~~Coordination between partitioned hubs~~, in the backlog ([0113](../standby/0113-backlog-and-dependencies.md)). The channel may still carry the current term to tell a returning hub to stand down ([0110](../failover/0110-failback-and-the-return-of-the-old-hub.md), section 1).

## 2. The provider interface

A small interface in `internal/notify`, so a provider is added without touching the callers (ARCH-6): **`Send`** (a message and its language), **`Receive`** (optional: a stream of incoming commands with the **identity the provider verified**, never the text only) and **`Health`** (can it work now; what is the last error, with no host or secret in it). The existing email, webhook and ntfy channels implement `Send`; Telegram implements all three. A provider may later be a plugin (phase 4); this file does not depend on that (ECO-2).

**First providers (maintainer): SMTP email and Telegram bot.**

- **Email: outbound only in the first version.** Reading a mailbox needs IMAP or POP, a second credential and a new kind of code, and **the sender of an email is not proof of anything** (the From header is written by the sender, SEC-3). So email **notifies** and cannot command. This is this file's proposal inside the maintainer's choice, and is stated as such: if email should also command, the cost is the IMAP code and a weaker identity.
- **Telegram: outbound and inbound.** The hub **dials out** to the Telegram API (long polling), so no port opens (ARCH-5); one Telegram account is bound to one Regulus user (section 3); the bot token is an **external credential**, sealed like the other channel secrets and **replicated** to the redundant hub ([0106](../standby/0106-replication-change-log-and-snapshot.md), section 2). **Only one hub polls at a time** (Telegram allows one consumer of a bot): the **active** hub polls; a **redundant** hub starts only when the active hub has been unreachable for the failover outage time ([0108](../failover/0108-failure-detection-terms-and-split-brain.md)); a fenced hub stops.

**Rejected for the first version** (maintainer deferred): a generic webhook as an out-of-band provider, and ntfy or Matrix as the self-hostable one. The ntfy and webhook channels still exist for alerts; they are not offered for the override.

## 3. An incoming command is proved, not believed

A chat account is **not** proof (issue #112). A command is accepted only if **all** of this holds:

1. **The sender is on an allowlist**: the **numeric Telegram user id** (never a display name or a username, which can change) of an account that an administrator **linked** to a Regulus user. Linking is done in that user's account settings by a **one-time code that the user sends to the bot**, with step-up (SEC-4), and an audit entry. Everyone else is ignored without an answer (SEC-1: deny by default).
2. **The command carries the user's current TOTP code** (maintainer: sender allowlist plus the administrator's TOTP). The code is checked with the existing **replay protection** (a TOTP step works once, so a message seen in the chat history is useless), and a **recovery code** is not accepted here.
3. **The command names the hub and the term it is meant for**: `override <hub id> <term>`. A command whose term is not the current one is refused, so an old command cannot be replayed into a later situation (NODE-2). The bot answers with what will happen and asks for a **second confirmation** (`yes`, with a new TOTP step) **for the commands that change the active hub**, in proportion to the damage (UX-7).
4. **The user holds the permission** for it now: a new named permission (proposal: `hub.failover`), and the effective right is the **intersection** with the user's current rights (SEC-5); a credential never exceeds its owner, and it can never create or manage credentials.

**Commands of the first version:** `status` (read only), `ack` (acknowledge: stops the repeats of section 5; changes nothing else), `override`, `failback` (confirm or refuse), `cancel-promotion`, `fence`. Anything else is refused and counted.

**Audit** (SEC-12): every accepted command and every refused one **from a linked account** is an entry with the user, the channel, the command and the result, **never the code and never the chat text**. Messages from senders that are not on the list are **counted, not logged one by one**, so a stranger cannot fill the audit log or push out what an administrator needs.

**A lost phone:** unlinking the account and revoking the user's sessions is the same action as for a lost API token; a message from a removed id is ignored at once.

## 4. What a message says

A message never carries a secret, a token or a TOTP code (SEC-6). It carries **the type of event, the term and a link or the name of the command** to act on. **Node names and addresses are left out by default** (SEC-13: nothing about the group leaves it without consent), and an administrator can switch them on per channel after seeing the exact text; the text of every event is **previewed** in the settings. The third party (the email server, Telegram) reads what is sent, and the settings page says so.

The texts exist in **English and Italian** (UX-1), chosen **per channel**; the hub sends codes and arguments, the catalog builds the words, as for the audit log.

## 5. Independence, rate limiting and escalation

- **Independence from the failing hub.** The redundant hub **has the channel configuration and the credentials** (replicated, sealed, re-sealed, tested daily, 0106) and can use them without the active hub. The **assumption**, written down: the message must leave by **a network path that does not share the failure being reported**; if both hubs lose their internet access, **no message leaves from the hubs at all**. Nothing inside the group can cover that, which is the reason for section 6.
- **Deduplication per event and term**: the same event in the same term is one message; a new term is a new event.
- **Exponential backoff** for repeats while an event is unresolved and not acknowledged (proposal: 5 minutes, then 15, then 1 hour, then every 6 hours), and a **periodic digest** instead of many single messages while the group is unstable (proposal: at most one digest an hour). Every number is a proposal, not measured.
- **Escalation:** an event not acknowledged within a limit (proposal: 30 minutes) is sent to **every** configured channel, not only the first one. `ack` stops the repeats.
- All bounded (ENG-6): the queue, the messages per hour, and the incoming commands per minute per sender.

## 6. The external uptime service: a question for the maintainer

The maintainer's note: *consider Pulsetic or UptimeRobot as the default, in order to reduce complexity.* The need is real: **a service outside the group is the only thing that notices when both hubs, or the whole site, are down**, and it needs no code of Regulus to do the watching. This file **adopts it as a recommended, documented option** (the `/healthz` check that `docs/alerts.md` already recommends, extended to the redundant hub, with how to read the answer of a fenced hub). Making it **the default** would contradict the principles in two ways, so it is not designed that way without the maintainer:

- **SEC-1 and SEC-13.** Something that is **on by default** and sends information about the group to a third party breaks "deny by default" and "nothing about the group leaves it without explicit consent". Even the fact that the hub is up is information about the group.
- **How it reaches the hub.** Either the service **polls** the hub, which needs the hub's address **reachable from the internet** (an exposure that is off until an administrator enables it, SEC-1), or the hub **sends a heartbeat** to an address given by the service, which carries a secret token in it; that is acceptable only when it is stored **sealed and never logged or returned, as a webhook URL already is** ([alerts.md](../../../alerts.md#where-messages-go)). I did **not** read the two vendors' documentation (no network access to them here), so what each service offers is **not verified** (ENG-1).

**What it can and cannot do:** it can **notify** that the hubs are down; it **cannot carry an override**, because it only sends alerts. So the Telegram path of section 3 is still needed for the override.

**The question:** may the external service be an **opt-in provider and a documented recommendation**, switched on by the administrator with a clear text about what the third party learns, instead of a default? If the maintainer wants it on by default, GOV-2 applies: the change is to the principles, not to this file.

## 7. Configuration

Where: **Settings → Notifications** in the dashboard, and the TUI; a Telegram channel is a new kind next to email, webhook and ntfy. The `failover` event kind is added to the list of event kinds a channel takes. Changing a channel's address or secret needs **step-up** (as in [alerts.md](../../../alerts.md#permissions-and-audit)). A **send test message** action exists for each channel, and for the incoming side a **test of the command path** (`status`). The link between a Telegram account and a user is in the account settings (section 3). All texts in English and Italian.

## Issues to open once the maintainer agrees

Not opened yet, on purpose: the Telegram channel kind with its sender allowlist and account linking; the incoming command path (identity, TOTP, term, confirmation, permission, audit); deduplication, backoff, digest and escalation; the settings screens and the preview; the documentation of the external uptime option. Related issues that exist: [#1085](https://github.com/Stellatinus/Regulus/issues/1085) (the replication-lag alert), [#1088](https://github.com/Stellatinus/Regulus/issues/1088) (the manual override of the redundant hub).

## Not verified

Everything here is design. Nothing receives a message today, no Telegram transport exists, and no vendor documentation was read.
