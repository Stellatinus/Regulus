# The out-of-band channel: notifying the administrator and the manual override (#112)

- **Status:** direction (the maintainer rejected the first proposal and chose the first providers, the way a command is secured and the rate-limit policy; this file is the revised design and waits for the maintainer's agreement on the open questions before any code, ENG-3)
- **Issues:** #112
- **Date:** 2026-12-15
- **Principles:** SEC-1, SEC-3, SEC-4, SEC-5, SEC-6, SEC-12, SEC-13, ARCH-4, ARCH-5, ARCH-6, NODE-2, NODE-6, UX-1, UX-2, ENG-1, ENG-3, ENG-6, ENG-7, GOV-2

The maintainer **rejected the first proposal** on 2026-12-14 (comment on #112, "different direction") and chose: the first providers are **SMTP email and a Telegram bot** (a generic webhook and a self-hostable provider, ntfy or Matrix, are deferred); an incoming override command is secured by **a sender allowlist plus the administrator's TOTP** (or a one-time code bound to the command and the term); alert storms are limited by **deduplication per event and term, exponential backoff and a periodic digest**; and, as a note, **consider an external uptime service such as Pulsetic or UptimeRobot as the default**, instead of building and configuring an uptime system of Regulus. This file is the revised design. Three points are **questions for the maintainer** because the direction given touches principles (section 9); everything else follows the direction given. The implementation issues are opened (section 9), and those that depend on a question carry `decision-needed`. Guide: [hub-redundancy.md, section 10](../../../hub-redundancy.md#10-out-of-band-channel-112).

## What is decided and what is a proposal

| Part | Result | Who decided |
|---|---|---|
| **Provider interface** (section 2) | `Send`, `Receive`, `Health` in `internal/notify`; a provider may later be a plugin | The shape is the issue's own proposal; the maintainer did not object. The details are this file's |
| **First providers** (section 2) | **SMTP email and a Telegram bot.** Rejected for now: a generic webhook and a self-hostable provider (ntfy or Matrix) as out-of-band providers | **The maintainer** (2026-12-14). That email is **outbound only** is this file's proposal inside that choice |
| **Command authentication** (sections 3 and 4) | A **sender allowlist plus the administrator's TOTP** (or a one-time code bound to the command and the term); threat analysis in section 4 | **The maintainer** chose the scheme (2026-12-14). Binding to a numeric id, the term in the command, the second confirmation and the permission are this file's |
| **Rate-limit policy** (section 6) | **Deduplication per event and term, exponential backoff, a periodic digest** | **The maintainer** (2026-12-14). The numbers are proposals, none measured (ENG-2) |
| **External uptime service as the default** (section 7) | Not decided: offered as a documented opt-in option; as a default it conflicts with SEC-1 and SEC-13 | **A question for the maintainer** |
| **Rejected first proposal** | The maintainer's rejection of 2026-12-14: webhook, ntfy and Matrix as the first providers, and a different choice of command security and rate limiting | The maintainer |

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

**Commands of the first version:** `status` (read only), `ack` (acknowledge: stops the repeats of section 6; changes nothing else), `override`, `failback` (confirm or refuse), `cancel-promotion`, `fence`. Anything else is refused and counted.

**Audit** (SEC-12): every accepted command and every refused one **from a linked account** is an entry with the user, the channel, the command and the result, **never the code and never the chat text**. Messages from senders that are not on the list are **counted, not logged one by one**, so a stranger cannot fill the audit log or push out what an administrator needs.

**A lost phone:** unlinking the account and revoking the user's sessions is the same action as for a lost API token; a message from a removed id is ignored at once.

## 4. Threat analysis of the command path

The channel can change which hub is active, so it is the most attractive door of the group. The assets are: the active hub, the manual override, and the bot token. **No threat in this table is mitigated by trusting the chat**; each row names what stops it, and what is left over.

| # | Threat | What stops it | What is left |
|---|---|---|---|
| T1 | **A forged sender** (a spoofed email From, a message made to look like it came from an administrator) | Email cannot command at all (section 2). In Telegram the identity is the **numeric user id that Telegram's own servers assert**, never a name, and only an id linked by the administrator is on the allowlist | Trust in Telegram's identity: a Telegram account takeover is T2 |
| T2 | **Takeover of the administrator's Telegram account** (SIM swap, stolen unlocked phone, a stolen session) | The command still needs the user's **current TOTP**, which the Telegram account does not give; a recovery code is not accepted; the permission is checked now (SEC-5) | If the **same phone** holds Telegram and the authenticator, one theft gives both. The settings page says so; a user can keep the code generator elsewhere |
| T3 | **Replay of a command** seen in the chat history, on a screen or in a backup | A TOTP step is accepted **once** (the replay protection that exists); the command names the **hub id and the term**, so it is worthless in a later situation (NODE-2); the second confirmation needs a **new** step | None found for a command within the same 30-second step and the same term: the first use wins |
| T4 | **Guessing the TOTP code** by a linked sender | The failed-attempt limiter that already guards the password and the code (`internal/auth/limit.go`: the attempt is reserved before the check) with the **sender id in place of the address**, and the budget of the **account** over all senders; a refused code is an audit entry from a linked account (ENG-6) | Whoever controls a linked account can use up its budget on purpose: that costs the channel for that user, not the hub (the console and the dashboard still work) |
| T5 | **A stranger writes to the bot**: noise, a flood, an attempt to fill the audit log | Messages from ids that are not on the allowlist are **ignored with no answer** and **counted, never logged one by one** (SEC-12); a bounded rate per sender and in all (ENG-6) | The bot's username is public: the count grows; a spike is one alert |
| T6 | **Theft of the bot token** (from the database, a backup, the redundant hub, a log, an error text) | Sealed like the other channel secrets, tied to the channel; replicated sealed and sealed again under the redundant hub's own key (0106); never in `config.yaml`, a command line, a log, an audit detail or an API answer (SEC-6) | Whoever has the token can **send** as the bot and **read** what Telegram gives it. They cannot command: that needs an allowlisted id and a TOTP. The token is revoked at Telegram and replaced; the settings say how. **The token is in the path of the request** that the Bot API defines: see question 3 of section 9 |
| T7 | **The third party reads the traffic**: Telegram (or the mail server) sees messages and commands | The message carries no secret, no TOTP of the previous command, no node names or addresses by default (SEC-13); the settings page says what the third party learns and previews each text | The **command text and its TOTP code pass through Telegram**; the code is single-use, but the metadata (that an override was made, when) is theirs |
| T8 | **Two hubs act on the same command**, or a fenced or old hub acts on it | Only the **active** hub polls (a redundant hub only after the outage time, a fenced hub never, section 2); the command carries the term and a hub of a lower term refuses it; the PostgreSQL active-hub lock stays ([#1043](https://github.com/Stellatinus/Regulus/issues/1043)) | During the hand-over of the poller a command may reach neither hub, and the administrator repeats it: a lost command is safe, a doubled one is refused by the one-time step |
| T9 | **A command used for something it was not meant for** (privilege through the channel) | A closed list of commands (section 3); each needs its permission now; the intersection with the owner's rights (SEC-5); no command creates or manages a credential; the hub refuses on its own (SEC-10) | A user with `hub.failover` can fail over the group: that is the permission's meaning |
| T10 | **A compromised hub abuses the channel** | It holds the bot token, so it can send messages. It cannot make an administrator's TOTP | A compromised active hub can do what an administrator can from the page (ARCH-4); it is out of scope, as in [0107](../trust/0107-cluster-trust-root-and-hub-channel.md) |
| T11 | **A message that makes an administrator act wrongly** (phishing, a fake alert, a text with a link) | A text is built by the hub from a code and arguments in a catalog (never from a node's own text); a link, if any, is the hub's own `public_url`; nothing in a message asks for a password or a code | A message that only looks like Regulus's, from another sender, cannot be told apart by the hub: the bot name is the administrator's to check |
| T12 | **The channel is down** (Telegram or the mail path is unreachable, or both hubs have lost the internet) | The override also works from the console on the redundant hub and the dashboard, which do not need the channel ([0108](../failover/0108-failure-detection-terms-and-split-brain.md)); a second configured channel receives the escalation (section 6) | Nothing leaves the hubs if both have no internet: the external check of section 7 is the only way to notice, and it cannot carry an override |

**Not claimed:** that the scheme is proved safe. It is a design against this list; nothing was tested against an attacker, and no code exists (ENG-1).

## 5. What a message says

A message never carries a secret, a token or a TOTP code (SEC-6). It carries **the type of event, the term and a link or the name of the command** to act on. **Node names and addresses are left out by default** (SEC-13: nothing about the group leaves it without consent), and an administrator can switch them on per channel after seeing the exact text; the text of every event is **previewed** in the settings. The third party (the email server, Telegram) reads what is sent, and the settings page says so.

The texts exist in **English and Italian** (UX-1), chosen **per channel**; the hub sends codes and arguments, the catalog builds the words, as for the audit log.

## 6. Independence, rate limiting and escalation

- **Independence from the failing hub.** The redundant hub **has the channel configuration and the credentials** (replicated, sealed, re-sealed, tested daily, 0106) and can use them without the active hub. The **assumption**, written down: the message must leave by **a network path that does not share the failure being reported**; if both hubs lose their internet access, **no message leaves from the hubs at all**. Nothing inside the group can cover that, which is the reason for section 7.
- **Deduplication per event and term**: the same event in the same term is one message; a new term is a new event.
- **Exponential backoff** for repeats while an event is unresolved and not acknowledged (proposal: 5 minutes, then 15, then 1 hour, then every 6 hours), and a **periodic digest** instead of many single messages while the group is unstable (proposal: at most one digest an hour). Every number is a proposal, not measured.
- **Escalation:** an event not acknowledged within a limit (proposal: 30 minutes) is sent to **every** configured channel, not only the first one. `ack` stops the repeats.
- All bounded (ENG-6): the queue, the messages per hour, and the incoming commands per minute per sender.

## 7. The external uptime service: a question for the maintainer

The maintainer's note: *consider Pulsetic or UptimeRobot as the default, in order to reduce complexity.* The need is real: **a service outside the group is the only thing that notices when both hubs, or the whole site, are down**, and it needs no code of Regulus to do the watching. This file **adopts it as a recommended, documented option** (the `/healthz` check that `docs/alerts.md` already recommends, extended to the redundant hub, with how to read the answer of a fenced hub). Making it **the default** would contradict the principles in two ways, so it is not designed that way without the maintainer:

- **SEC-1 and SEC-13.** Something that is **on by default** and sends information about the group to a third party breaks "deny by default" and "nothing about the group leaves it without explicit consent". Even the fact that the hub is up is information about the group.
- **How it reaches the hub.** Either the service **polls** the hub, which needs the hub's address **reachable from the internet** (an exposure that is off until an administrator enables it, SEC-1), or the hub **sends a heartbeat** to an address given by the service, which carries a secret token in it; that is acceptable only when it is stored **sealed and never logged or returned, as a webhook URL already is** ([alerts.md](../../../alerts.md#where-messages-go)). I did **not** read the two vendors' documentation (no network access to them here), so what each service offers is **not verified** (ENG-1).

**What it can and cannot do:** it can **notify** that the hubs are down; it **cannot carry an override**, because it only sends alerts. So the Telegram path of section 3 is still needed for the override.

**The question:** may the external service be an **opt-in provider and a documented recommendation**, switched on by the administrator with a clear text about what the third party learns, instead of a default? If the maintainer wants it on by default, GOV-2 applies: the change is to the principles, not to this file.

## 8. Configuration

Where: **Settings → Notifications** in the dashboard, and the TUI; a Telegram channel is a new kind next to email, webhook and ntfy. The `failover` event kind is added to the list of event kinds a channel takes. Changing a channel's address or secret needs **step-up** (as in [alerts.md](../../../alerts.md#permissions-and-audit)). A **send test message** action exists for each channel, and for the incoming side a **test of the command path** (`status`). The link between a Telegram account and a user is in the account settings (section 3). All texts in English and Italian.

## 9. Questions for the maintainer, and the issues

**Questions** (kept open on purpose; nothing is worked around, GOV-2):

1. **The external uptime service as the default** (section 7): may it be an opt-in provider and a documented recommendation instead of a default? A default conflicts with SEC-1 and SEC-13.
2. **Is "an allowlisted identity plus the current TOTP plus a second confirmation" accepted as the step-up of SEC-4 for a command over the channel?** The step-up of the dashboard is the **password and a code** ([authentication.md](../../../authentication.md)); a password must not be typed into a chat (SEC-6). The scheme follows the maintainer's own choice (allowlist plus TOTP), so this is a reading of SEC-4 to confirm, not a contradiction found; if the answer is no, the override over the channel is limited to a **notification with a link** and the commands wait for another way.
3. **The bot token is part of the address of every Telegram Bot API request** (`/bot<token>/method`, written from what is known of the API; the vendor's documentation was not read here). SEC-6 says a secret is never in "an address" and is sent only to its own host over TLS. The design stores it sealed, builds the address in memory only, and removes it from every error text and log; the existing webhook channels already keep a URL that carries a token the same way ([alerts.md](../../../alerts.md#where-messages-go)). Whether that satisfies SEC-6 for a provider whose API requires it, or whether Telegram is to be reached some other way, is the maintainer's.
4. **Email is outbound only in the first version** (section 2): is that right, or must a mailbox also command (IMAP, a second credential and a weaker identity)?

**Implementation issues** (all `Part of the epic #103`; the milestone is M4 "Separate hub and agent", where the epic and every sibling sub-issue are, as the [roadmap](../../project/releases/2026-11-28-roadmap-phases-milestones.md) puts phase 3 there; related and **not duplicates**: [#716](https://github.com/Stellatinus/Regulus/issues/716) notification routing and [#718](https://github.com/Stellatinus/Regulus/issues/718) channel providers as plugins, both M6, which a built-in provider does not wait for):

- [#1149](https://github.com/Stellatinus/Regulus/issues/1149): the provider interface and the `failover` event kind.
- [#1150](https://github.com/Stellatinus/Regulus/issues/1150): the Telegram channel: outbound messages, one polling hub at a time, the sealed token (`decision-needed`: question 3).
- [#1151](https://github.com/Stellatinus/Regulus/issues/1151): the incoming command path: allowlist, linking, TOTP, term, confirmation, permission, audit (`decision-needed`: question 2).
- [#1152](https://github.com/Stellatinus/Regulus/issues/1152): the notification policy: deduplication, backoff, digest, escalation.
- [#1153](https://github.com/Stellatinus/Regulus/issues/1153): the settings screens, previews and tests (Frontend).
- [#1154](https://github.com/Stellatinus/Regulus/issues/1154): the documentation of the external uptime option (`decision-needed`: question 1).
- [#1155](https://github.com/Stellatinus/Regulus/issues/1155): the `[Test]` on real machines.

Existing: [#1085](https://github.com/Stellatinus/Regulus/issues/1085) the replication-lag alert, [#1088](https://github.com/Stellatinus/Regulus/issues/1088) the manual override of the redundant hub, [#1079](https://github.com/Stellatinus/Regulus/issues/1079) the read-only dashboard with the override.

## Not verified

Everything here is design. Nothing receives a message today, no Telegram transport exists, and no vendor documentation was read.

## Partial code (#1151), disabled

A skeleton of the command authentication exists in `internal/hub/oob.go`: the link routes, the message handler, the TOTP check, the `hub.failover` permission and the audit events. It follows the **proposed** scheme and does not answer question 2. **It is not available:** no transport, hub identity, term or command execution is wired, so `/api/account/oob/link` answers `501` and messages are refused. Before it is enabled: the answer to question 2, the Telegram transport, keeping links and replay state in the shared database instead of one hub's memory (NODE-6), and the dashboard and TUI screens.
