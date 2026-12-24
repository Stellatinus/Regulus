# Alerts

**Status: design (#386); the evaluator (#404), delivery (#414), alert API (#415) and channel API and forms (#650, #727) are implemented.** This page is the agreed design; the remaining implementation issues listed at the end build the rest. What exists: the tables, the evaluator and the state machine (`internal/alerts`), run by the hub every 30 seconds, plus the channels API and Settings forms (#650, #727). A change of state is a line in the hub log, an audit event when an alert opens or resolves, and a message to every enabled channel that takes alerts. See [What exists](#what-exists-404). Today Regulus shows the state of every server, but nobody is told when something goes wrong: the dashboard has to be open and looked at. The certificate warning of #245 is a log line and a field of the API, not a message to a person.

## What an alert is

An **alert** is a record on the hub that says one **condition** is true for one **subject** (a server, the hub, a certificate). It has a **state**, and **notifications** go to **channels** when the state changes. Rules are evaluated **on the hub, from the data it already has** (the registry, the metrics history, the certificate dates, the update state): no new data is collected for alerts, and nothing runs on the servers.

| Term | Meaning |
|---|---|
| Condition | A kind of problem the hub can see, with a threshold and a duration (table below). |
| Rule | A condition with its settings (on or off, threshold, duration, severity). One rule per condition at first; per-server overrides later. |
| Alert | The record of a rule being true for a subject: `open`, `acknowledged`, `resolved`. |
| Channel | Where a message goes: the dashboard list (always), email (SMTP) or a webhook. |

## Conditions and defaults

Defaults are **quiet**: a condition fires only after it has held for a while, and a threshold is set where a person should act, not where something is merely busy. Every number is a setting of the rule.

| Condition | Fires when | Default | Severity | Data it reads |
|---|---|---|---|---|
| `agent_offline` | an enrolled agent has no connection | 5 minutes | critical | registry presence (`last_seen`) |
| `disk_full` | a mounted file system is fuller than the threshold | 90% for 10 minutes; 97% is critical | warning, critical | the disks of the latest report |
| `memory_high` | memory in use (without cache) is above the threshold | off by default | warning | the metrics history |
| `cpu_high` | CPU is above the threshold | off by default | warning | the metrics history |
| `certificate_ending` | the CA, the listener or an agent certificate ends within the period | 30 days; 7 days is critical | warning, critical | the dates of #245 |
| `update_failed` | a rollout failed for a server, or an update was rolled back | at once | warning | rollout state and helper result |
| `hub_lock_lost` | this hub lost the active-hub lock to another | at once | critical | the PostgreSQL lock (#217) |
| `units_behind` | units of this version are missing or different on the hub or on an agent (#691, [updates](updates.md#the-alert-for-units-left-behind-691)) | at once, closed after 1 minute of matching | warning | the hub's own unit comparison, the agents' unit reports |
| `automation_restore_failed` | something an automation started for a run (`whenOff: keep`) could not be stopped again, so it may still be running (#1169) | at once, closed after 1 minute without a pending failure | warning | the hub's remembered keep states |
| `node_link_degraded` | the network path between a node and this hub is bad (loss ≥ 5 %, or RTT ≥ 150 ms, or jitter ≥ 50 ms) | off by default; opens after 3 consecutive bad *scheduled* probes, resolves after 2 good ones | warning | the stored link quality probes ([link-quality.md](link-quality.md), #478; agreed, not built) |

CPU and memory are off by default because a busy server is not a broken one; an administrator who wants them turns them on with a threshold and a period (for example 95% for 30 minutes). A server that is offline raises only `agent_offline`: the other conditions of a server that is not reporting are not evaluated, so one outage is one alert. `node_link_degraded` is part of the design agreed in #478 and not built: it is about the node-to-hub path only (not the internet), and a probe requested by hand never opens or resolves it.

## State and no repeat storm

```
          condition true for the whole duration
   (none) ───────────────────────────────────────► open ──── acknowledge ───► acknowledged
                                                     │                             │
                          condition false for        │      condition false        │
                          the whole recovery time    ▼      for the recovery time  ▼
                                                  resolved ◄───────────────────────┘
```

- **One message per change of state**: when an alert opens, when its severity goes up, and when it resolves. A flapping condition cannot send a message per sample: it opens only after its duration, and it resolves only after it has been false for a **recovery time** (default the same as the duration, at least one minute).
- An **acknowledged** alert stays on the list and sends nothing more until it resolves; acknowledging records who and when.
- An optional **reminder** (off by default; hours) repeats a message for an alert that is open and not acknowledged.
- When the hub starts it does not announce again the alerts that were open before it stopped; their state is in the database. An alert is not resolved only because the hub restarted: after a restart every condition needs a fresh evaluation window of one report before it can resolve.
- A server that is revoked or removed resolves its alerts with the reason `subject_gone`.

## Alerts and automations

An alert is a **trigger** of an automation: `alert.opened` and `alert.resolved` fire once per change of state, never per sample, and an acknowledged alert starts nothing more. The channels do not change; an automation's own message goes through channels that take the new event kind `automations`. See [Automation designer](automations-designer.md).

## Where messages go

- **The dashboard** always shows the list of open and acknowledged alerts (a badge in the header, a page **Alerts**). This needs no setup.
- **Email (SMTP)** with a host, a port, STARTTLS or TLS, a user and a password, a sender and a list of recipients. The hub sends plain text.
- **A webhook**: an HTTPS URL that receives a JSON `POST` for each change of state, with a `HMAC-SHA256` signature header made with a per-channel secret, so the receiver can check who sent it. The URL is a secret (it often carries a token) and is stored like one. A webhook is retried a few times with a delay and then gives up with a log line and an `alert_delivery_failed` audit event; delivery never blocks the evaluation.
- **ntfy (a push message to a phone, #725; moving to a `notify.channel@1` plugin in #1047 / #1232)**: a message to a topic of an ntfy server, with an optional access token. https only, no credentials in the address, no redirect, an error that never names the server, the topic or the token. The **topic is a secret** (a long random one is made when none is given and shown once; the standard ntfy app subscribes to it), it travels in the body of the request and not in the address, and a channel can be **minimal** ("something needs your attention", with no server name and no number) for an ntfy server the administrator does not run. By the 2026-12-14 decision ([1047](decisions/monitoring/alerts/1047-ntfy-moved-to-notify-channel-plugin.md), `ECO-8`), ntfy is moving out of the core into a `notify.channel@1` plugin (Stellatinus/Regulus-Plugins#77) with end-to-end encryption only and no plain-text fallback; existing channels will be preserved across the upgrade (#1232, `UPD-1`, `UPD-6`). A critical alert is priority 5, a warning 4, a resolution 3.
- **Shared delivery code.** Email and webhooks are written once, in one package (`internal/notify`), because #112 (the out-of-band channel for failover) and #157 (Regulus Access notifications) need the same two transports. Alerts are the first user. What differs is *which events* a channel receives: a channel lists the kinds of event it takes (`alerts`, `automations` since #1171, and later `failover`, `access`), so an administrator can send alerts to a mailing list and failover messages only to a phone.
- **Automations (#1171).** The `notify` action of an automation ([automations designer](automations-designer.md)) goes through these same channels, as the event `automations`: a channel takes it only when an administrator ticks it (off by default; a channel made before it existed does not), the form and the API (`events`) show it, and `notify.Dispatcher.SendAutomation` is the entry point the action calls (the runtime, #1168, is not built yet). The `detail` text goes to the channel in the message (email text, `data.detail` of a webhook with `kind` `automation.notify`, ntfy body) and is **never written to the audit log or the hub log**; a minimal ntfy channel shows neither the detail nor the name of the automation. See [the decision](decisions/monitoring/alerts/1171-notification-channels-take-automations.md).

## While the hub is down

Alerts are evaluated by the hub, so a hub that is down raises none: that is exactly the case of #112 (out-of-band channel and manual override), which belongs to the redundant hub design and is not solved here. What alerts do cover: a redundant hub that takes over (#103) evaluates the same rules from the same database, so a failover loses at most the time of the takeover; and `hub_lock_lost` tells the administrator that the active hub changed. For a single hub, the advice in this page is an external check of `/healthz` (any uptime monitor) or a Prometheus alert on `up` (see [Metrics for Prometheus](metrics.md)).

## Permissions and audit

A user can **dismiss** an alert that has not resolved (`POST /api/alerts/{id}/dismiss`, `alerts.read`): it is hidden for that user only (#690). `units_behind` is listed, acknowledged and dismissed only with `core.update` (404 without it). Its audit entries hold the units and the command in full.

- `alerts.read`: see the alerts and the rules (viewer, operator and admin by default).
- `alerts.acknowledge`: acknowledge an alert (operator and admin).
- `alerts.manage`: change rules and channels, send a test message (admin only). Changing a channel's address or secret needs step-up (see [Authentication](authentication.md)), because it decides where information about the servers is sent.

Audit events: `alert_opened`, `alert_resolved` (actor `system`), `alert_acknowledged`, `alert_rule_changed`, `alert_channel_changed` (with the channels' API, not yet), `alert_delivery_failed` (actor `system`, #414). Each carries a code and arguments, so the dashboard shows it in the language of the page (see [Design decisions](decisions.md)).

## Secrets

The SMTP password, the webhook URL and the webhook signing secret are **not** in `config.yaml` or the environment file: an administrator sets them in the dashboard, and the hub keeps them in the database **encrypted with the same key as the two-factor secrets** (`secret.key`). The API never returns them: it returns `set: true` (and a `********` placeholder in the form), like the database password. A backup (#253) includes `secret.key`, so the channels survive a restore.

## Texts

Every text of the alerts feature is in English and Italian from the first version: the condition names and descriptions, the dashboard page, the audit events and the messages the hub sends. A message is built from a code and arguments, so an email can be written in the language chosen for the channel (a setting of the channel, default the hub's language).

## What is not in the first version

Per-server and per-group rules, maintenance windows, escalation chains, chat integrations other than a webhook, and alerts on the logs. Trend alerts (disk full in N days) need the persistent metrics history of #387.

## What exists (#404)

- **Tables** (migration 0020): `alert_rules`, one row per condition, written with the defaults above the first time the hub runs and never overwritten by it (a later release that changes a default does not change a rule an administrator may have set; a new condition is added with its default); `alerts`, one row per alert, resolved ones kept 90 days as history, at most one that is not resolved for a condition and a subject (a unique partial index).
- **Evaluator** (`internal/alerts`): the hub builds a `Snapshot` (the registry and last seen times, the latest reports, the certificate dates, the failed rollouts, the lock) every 30 seconds and calls `Evaluate`. A *finding* is a condition that is true now for one subject. The engine keeps in memory, per condition and subject, since when it has been true, since when at the critical level and since when false. An alert **opens** when the finding has held for the rule's duration, **raises** to critical only when the critical level has held for the duration too, and **resolves** when the finding has been absent for the recovery time (the rule's, else its duration, never under one minute). `agent_offline` counts from the time the server was last seen, so a restart of the hub does not delay it.
- **One message per change of state**, to a `Notifier`, after the change is written: `opened`, `escalated`, `resolved` (with the reason `recovered`, `subject_gone` or `rule_disabled`) and, when a rule has a reminder, `reminder`. A drop of severity sends nothing. An **acknowledged** alert sends nothing more, not even a raise, but still resolves with a message. Acknowledging is `Engine.Acknowledge`; the API that calls it is a later step.
- **A server that is not reporting** (offline, an update-only session, a last report older than three intervals) is not evaluated for disks, memory or CPU: its disk alerts neither fire nor resolve until it reports again, so one outage is one alert.
- **A server that is gone** (revoked, removed) resolves all its alerts at once with `subject_gone`; so do its certificate alerts.
- **A restart of the hub** does not announce again what is in the table. The memory of the trackers is lost, so a condition that was true needs its duration again to open (if it has no alert yet) and one that is false needs its recovery time again to resolve.
- **`hub_lock_lost`** is evaluated by the hub that lost the lock, at once (`demote`), with a snapshot that limits the evaluation to that one condition; it resolves after the usual recovery time once the hub holds the lock again and the timers run.
- **`update_failed`** is a server whose entry in the last rollout is `failed` (which includes an update the installer rolled back) and that does not run the target version now. It resolves when a later rollout, or a manual update, no longer shows it.
- **Subjects** are `agent:<id>`, `agent:<id>:disk:<mount>`, `agent:<id>:update`, `cert:ca`, `cert:listener`, `cert:agent:<id>` and `hub`; the arguments of an alert (`server`, `mount`, `percent`, `days`, ...) are what the later messages are built from.
- Verified with unit tests on a fake clock and a real database (SQLite and PostgreSQL), and two hub tests. Not verified: a real mail server or a real outage (the `[Test]` of step 5).

## What exists (#414)

- **`internal/notify`** (written once, for alerts now and for #112 and #157 later): `Channel` (a name, a kind `email`, `webhook` or `ntfy`, on or off, the kinds of event it takes, a language `en` or `it`), `Store` (the table `notify_channels`, migration 0021, on both databases), `Dispatcher` (the queue and the workers), and the two transports.
- **Secrets.** The SMTP password, the webhook URL (it often carries a token) and the webhook signing secret are stored **sealed** in one column: AES-256-GCM under a key derived from `secret.key` (HKDF, its own label, not the two-factor one), tied to the channel's id so a value copied into another row does not open. A listing (`Store.List`) has `PasswordSet`, `URLSet` and `SecretSet` and never a value. A channel made with no signing secret gets one (32 random bytes in hexadecimal), returned once by `Create` and nowhere else. An update that leaves a secret empty **keeps** the stored one. A backup that includes `secret.key` includes the channels (the table is exported with the rest).
- **Email.** `net/smtp` with **STARTTLS** (required: a server that does not offer it is an error, never a fall back to plain text), **TLS** from the first byte, or **none** (for a relay on the same machine; a password is never sent over it, and a channel with a password and no TLS is refused when it is made). The certificate and the name are always checked. Plain text, UTF-8, the body quoted-printable and the subject encoded; a line break in any header value is removed, and an address with one is refused. At most 20 recipients. One attempt is bounded by 30 seconds.
- **Webhook.** A JSON `POST` to an **https** URL without a user name or password in it: `{"id", "event", "kind", "sent_at", "data"}`, with the headers `X-Regulus-Signature: sha256=<hex>`, `X-Regulus-Timestamp` (Unix seconds), `X-Regulus-Event` and `X-Regulus-Delivery` (the `id`, the same in every retry, so a receiver can drop a duplicate). **The signature is `HMAC-SHA256(secret, timestamp + "." + body)`**, so a receiver that checks the time refuses a replay as well as a forgery; `notify.Verify` does it in constant time. Anything but a 2xx is a failure. **Redirects are not followed** (the message and its signature must not go somewhere the administrator did not set), the timeout is 15 seconds, and an error never carries the URL.
- **Retries.** A failed delivery is tried again after 5 seconds, 30 seconds, 2 minutes and 10 minutes (five attempts), then gives up: one log line and the audit event `alert_delivery_failed` (actor `system`; the channel, its kind and the number of attempts; **not the reason**, which can name hosts and paths and stays in the log). The retries wait in memory: a hub that stops loses them (the alert is still on the list). Email and webhooks are retried the same way.
- **It never blocks the evaluation.** `Dispatcher.Send` only puts the message in a bounded queue (256) and returns; the workers (4) read the channels, deliver and wait. A full queue drops the message, counts it and logs it. A receiver that hangs holds one worker for at most its timeout and does not delay the others (tested with a receiver that never answers: twenty evaluations finish at once, and the email on the other channel is sent).
- **What is sent.** One message for each change of state the engine reports: `alert.opened`, `alert.escalated`, `alert.resolved` (with the reason) and `alert.reminder`. The email subject is `[Regulus] <severity>: <condition> — <server> (<what happened>)`, written in the channel's language (English or Italian; the texts are in `internal/hub/alerts_notify.go`); the webhook's `data` is `{change, previous, reason, alert}` with the alert as `GET /api/alerts` shows it.
- **Where it runs.** With the other timers, in the hub that holds the active-hub lock (it starts again when a hub takes over).
- **The API of the channels (#650):** `GET /api/alerts/channels`, `POST /api/alerts/channels`, `PATCH` and `DELETE /api/alerts/channels/{id}` and `POST /api/alerts/channels/{id}/test`, all with `alerts.manage` (the list too: it shows where information about the servers goes), and every change and the test with a recent proof of the password (an API token never passes it). `kind` is `email` (`email`: host, port, security, username, from, to, password) or `webhook` (`webhook`: url, https only, and secret). A password, a webhook URL and a signing secret are **never returned**: the list says `password_set`, `url_set` and `secret_set`; a webhook made without a secret gets one of 64 characters, returned once as `generated_secret`. A `PATCH` changes the fields sent and keeps a secret that is not sent; the kind cannot change. The test sends one message now, once, even when the channel is off, and answers `200` `{"sent": true}` or `502` `alert_channel_test_failed` **without the reason** (a mail server's or a receiver's own words can carry a host or the secret URL, so the reason is in no answer and no log line); one test every 10 seconds for the whole hub (`429` `alert_channel_test_limited`, with `Retry-After`). Errors: `alert_channel_invalid` (400, with the reason about the input in `args.detail`), `alert_channel_name_taken` (409), `alert_channel_not_found` (404), `alert_channels_unavailable` (404, no store). Audit: `alert_channel_changed`, whose `code` says what happened (`alert_channel_created`, `_changed` with the names of the fields, `_deleted`, `_test_sent`, `_test_failed`), never a value. **Not done:** the dashboard forms (step 3 of #386) and the `[Test]` with a real mail server and receiver (#647). The `[Test]` with a real mail server and a real receiver. A channel's `events` list knows `alerts` and `automations` (#1171); a channel made without `events` takes `alerts` only, and a value that is not one of them is `alert_channel_invalid`.
- **ntfy (#725, #726):** the migration 0025 widens the check on the kind of a channel; it is **strict** (a rebuild of the table on SQLite, a replaced constraint on PostgreSQL), so a rollback past it restores the database, as `docs/updates.md` says for a contract step. The API takes `kind: ntfy` with `ntfy: {server, topic, token, minimal}`; `generated_topic` is in the answer that makes the channel and never again.
- **Existing installations:** the table comes with the migration the new executable runs at its first start, so an updated hub has it; there is no file, unit or setting outside the database to bring (`docs/updates.md`).

## What exists (#415)

- **Endpoints** (`internal/hub/alerts_api.go`, all in `openapi.yaml` and [HTTP API](http-api.md)): `GET /api/alerts?state=&limit=` (`alerts.read`; by default open and acknowledged, `state` is one state, a comma-separated list or `all`; newest first), `POST /api/alerts/{id}/acknowledge` (`alerts.acknowledge`; body `{}`; `409 alert_not_open` for one that is acknowledged or resolved, `404 alert_not_found`), `GET /api/alerts/rules` (`alerts.read`) and `PATCH /api/alerts/rules/{condition}` (`alerts.manage`; the fields sent change and the others stay, with durations in seconds from 0 to a year; a rule that does not make sense is `400 alert_rule_invalid` with the engine's reason in `args.detail`, and nothing is saved). They are thin: the engine's `List`, `Acknowledge`, `Rules` and `SetRule` do the work, and a change applies at the next evaluation.
- **Permissions** (`internal/auth`): `alerts.read` (the built-in roles *viewer*, *operator* and *admin*), `alerts.acknowledge` (*operator*, *admin*) and `alerts.manage` (*admin*; a custom role may be given any of them). The built-in roles live in the code, so an installation that is updated has them without a migration; a **custom role** does not get `alerts.read` by itself.
- **Audit events**, each with a code and arguments and a text in English and Italian: `alert_opened` and `alert_resolved` (actor `system`, written when the engine tells the hub's notifier; the detail is the condition, the server, and the severity or the reason), `alert_acknowledged` (the person) and `alert_rule_changed` (the person; the condition and the new numbers). A raise of severity and a reminder are **not** events: they are messages of delivery (#414). The four are in the *Servers and updates* group of Recent activity. `alert_channel_changed` and `alert_delivery_failed` come with the channels (#414 and the issue that follows it).
- **Not done:** step-up for changing a rule. The design asks for it only when a **channel** changes (it decides where information about the servers goes); a rule changes how often a person is told. Revisit it with the channels API.

## Implementation issues

1. Rules, alert state and storage: the tables, the evaluator on the hub, the defaults above, with unit tests on a fake clock (M4).
2. Delivery: `internal/notify` with SMTP and signed webhooks, retries, the secrets in the database (M4). **Done in #414** (the channels' API and forms are a follow-up).
3. Dashboard: the **Alerts** page, the header badge, the rule and channel forms, in English and Italian (M4).
4. API, permissions, audit events and `docs/http-api.md` (M4). **Done in #415** for the alerts and the rules; the channels follow with delivery.
5. `[Test]`: email through a real mail server and a webhook receiver, a server that goes offline and comes back, a flapping disk (M4).
