# Architecture

How Regulus fits together **today**, written for someone who has not seen the code. [README.md](../README.md) says what Regulus is, and the [documentation index](README.md) says where to read how to use it, [decisions.md](decisions.md) says why things are the way they are and what is open. This page says how the parts work, and links each statement to the code or to an issue.

Status words used below: **implemented** (the code exists and has tests), **planned** or **designed** (an issue or document exists, no code), **unverified** (the code exists but has not run on a real system; see #81). Nothing on this page is described as verified on a real machine: the release, the packages and the update path have not been tested on one yet (#81).

Terms are used as the code uses them. They are provisional; see the glossary when it exists (#116).

## 1. Components and roles

| Part | What it is | Where |
|---|---|---|
| **Hub** | The process everything talks to: serves the dashboard and the HTTP API, accepts agents, keeps the database, drives updates. | `regulus hub`; `internal/hub` |
| **Agent** | Reports one machine (system information, heartbeat, metrics) to a hub and runs the commands the hub sends. | `internal/agent` |
| **Built-in agent** | The agent that runs *inside* the hub process, so the hub's own server is managed like any other. Agent id `local`. On by default (`builtin_agent`). | `internal/hub/hub.go` (`BuiltinAgentID`, `startBuiltinAgent`) |
| **Remote agent** | The same agent code, run as `regulus agent` on another server. | `cmd/regulus/agent.go`, `internal/agent/remote.go` |
| **Console** | The full-screen terminal interface (`regulus` or `regulus console`) and its scriptable twins `regulus status` and `regulus config`. | `internal/console`, `cmd/regulus/console.go` |
| **Dashboard** | The React + TypeScript web interface, built by Vite and embedded in the binary. | `dashboard/`, `internal/webui` |

There is **one executable**, `regulus`. The role is chosen by the subcommand: `hub`, `agent`, `console` (the default), `status`, `config`, `update-apply`, `plugin-apply`, `version` (`cmd/regulus/main.go`). The binary does not read a "role" setting.

The file `/etc/regulus/role` exists, but only for packaging: `install.sh --role agent` writes the word `agent` there and the package scripts read it to decide which directories and systemd units to set up (`packaging/install.sh` `set_role`, `packaging/scripts/postinstall.sh`). A hub install has no such file.

What runs on a machine depends on how it was installed (#16 is the open work to split the two roles fully):

| Setup | Processes | Notes |
|---|---|---|
| Hub with built-in agent (default) | `regulus hub` (`regulus.service`), agent inside it | Remote agents are off until `agent_listen` is set. |
| Hub only | `regulus hub` with `builtin_agent: false` | The hub's server is not managed. |
| Agent only | `regulus agent` (`regulus-agent.service`) | Needs `/etc/regulus/agent.yaml`; connects out to a hub. |

A separate, smaller agent package and turning an agent server into a hub are **designed, not implemented** (#102, #105). Hub redundancy and failover are the epic #103.

```mermaid
flowchart LR
    B["Browser: dashboard"] -- "HTTP(S) 127.0.0.1:8080 by default, session cookie" --> H
    C["Console / regulus status"] -- "Unix socket regulus.sock" --> H
    subgraph HUBP ["Hub process: regulus hub"]
        H["HTTP server<br/>API, /api/stream, dashboard files"]
        A["Agent service<br/>gRPC AgentService + EnrollmentService"]
        BA["Built-in agent 'local'"]
        DB[("SQLite regulus.db")]
        CA["CA + secret.key<br/>in the data directory"]
        H --- A
        H --- DB
        A --- DB
        BA -- "in-process transport<br/>(no network port)" --> A
    end
    R1["Remote agent 1"] -- "outbound gRPC, TLS 1.3 + client cert<br/>agent_listen, e.g. :8443" --> A
    R2["Remote agent 2"] -- "outbound gRPC, TLS 1.3 + client cert" --> A
```

*Sources: `internal/hub/hub.go` (`Serve`, `serveAgents`, `startBuiltinAgent`), `internal/inproc`, `internal/localstatus`.*

## 2. The agent–hub contract

**Definition.** `proto/regulus/agent/v1`: `agent.proto` has `AgentService` (`Connect`, a bidirectional stream, and `FetchUpdate`, a server stream that sends release files to an agent) and `enrollment.proto` has `EnrollmentService` (`Enroll`). The Go code is generated into `internal/gen` with `make proto`; CI fails if the committed code is out of date (`make proto-check`). *Implemented.*

**Transport.**

- Remote agents connect **outbound** to the hub's agent listener: gRPC over TLS 1.3, with the hub's own CA and a client certificate per agent (`pki.CA.ServerTLS`, `pki.PinnedClientTLS`: `MinVersion: tls.VersionTLS13`). The listener is **off by default**: it starts only when `agent_listen` is set (`internal/hub/hub.go` `serveAgents`). No inbound port is needed on managed servers.
- The built-in agent uses the same service over `internal/inproc`, an in-memory gRPC transport with no network port and no certificate. It has no verified identity (`identityFrom` in `internal/hub/agent_net.go` finds none for it).

**A connection (`Connect`).** The agent sends `Hello` with its version, system information and the protocol range it speaks. The hub answers `Welcome` (the negotiated protocol version, the heartbeat interval, the metrics interval) or `Reject` with a reason (`internal/hub/agents.go` `Connect`). After that the agent sends `Heartbeat` and `MetricsReport` messages and the hub may send `Command` messages (`Ping`, `SetIntervals`, `ApplyUpdate`), each answered with a `CommandResult`.

- Heartbeat default: every 15 s. An agent silent for 2 intervals is reported `stale` in the API, for 3 intervals it is dropped (`defaultHeartbeatInterval`, `staleAfter`, `missedHeartbeats`).
- Keepalive (HTTP/2 PING, `internal/protocol/keepalive.go`): the agent pings after 30 s without hearing from the hub and drops the connection after 10 s without an answer, so a dead hub is noticed within about 40 s; the hub allows a ping every 15 s at most and pings a silent agent the same way. Reports collected while the hub is away are kept by the agent and replayed into the stored history when it is back (#334, "Persistent metrics history" below).
- Metrics: the hub keeps the last hour per agent, at most 3600 samples, **in memory only** (`internal/hub/metrics.go`).

**Versions: protocol, and N / N-1.** Two separate checks (#17):

1. *Protocol version* (`internal/protocol`): the agent sends the range it speaks, the hub picks the highest both understand (`protocol.Negotiate`), and the agent checks that the hub picked one it speaks. Today `Version` and `MinSupported` are both `1`.
2. *Release series* (`internal/update/compat.go`, `CheckCompat`): the hub gives full service to agents of its own release series and the previous one (same minor, one minor behind, or any release of the previous major). The hub is therefore updated first. A development build is never judged.
3. *Update-only session* (#212): an **enrolled** agent that fails either check because it is too old (not because it is newer) is still admitted, with `Welcome.update_only`: it speaks only the frozen update contract (`protocol.UpdateContract`), its metrics are ignored, it gets no command but `Ping` and `ApplyUpdate`, and the rollout takes it straight to the hub's version. Only an agent newer than the hub, or one without a certificate, is refused (`Reject_REASON_UNSUPPORTED_PROTOCOL_VERSION`, `Reject_REASON_AGENT_TOO_OLD`); the agent keeps asking every few seconds.

The list of all contracts between versions, and the rules and CI checks for changing them, is in [Versioning](versioning.md).

## 3. Trust and identity

Everything here is in `internal/pki` (certificates) and `internal/fleet` (tokens and the registry). *Implemented; unverified on a real second server (#81).*

- **Certificate authority.** At the first start with a database the hub creates a CA in `<data_dir>/pki/` (`ca.crt`, `ca.key`; the key is readable by the owner only). The CA is valid for 20 years (`pki.go` `caValidity`). Elliptic-curve P-256.
- **Hub certificate.** The agent listener's certificate is made at every start, is valid for one year, is not stored (`ServerCertificate`) and is **replaced 30 days before it ends** while the hub keeps running (`ServerTLSRenewing`, the hub logs the new end date), so a hub that is not restarted for a year does not lock its agents out. The certificate of an agent is another matter: it lasts five years and has no renewal yet (#128).
- **End dates (#245).** The hub keeps the end of each agent's certificate in `agents.cert_not_after` (written at enrollment; for an agent enrolled before the column existed, filled in by `fleet.CertificateSeen` from the certificate it presents on its next stream, in `requireAgent`), reads the CA's from `ca.crt` (`CA.NotAfter`) and remembers the listener's current one in memory. `Hub.Certificates` (`internal/hub/certs.go`) puts them together for `GET /api/certificates`, `cert_not_after` in `GET /api/agents` and the local status socket (`regulus status` shows the soonest one and a Health check). While the CA or an agent certificate (not revoked) ends within 90 days, the hub logs one warning a day (`certificates end within 90 days`, with the way to renew); the listener is never warned about, it renews itself. *Unverified on a real machine.*
- **Fingerprint pinning.** The agent does not use public certificate authorities. It is given the SHA-256 fingerprint of the hub's CA (`sha256:…`, shown by the dashboard and in the hub log as `ca`) and accepts a connection only if the chain contains a CA with that fingerprint (`pki.PinnedClientTLS`, `verifyPinned`). This is why the token is never sent to an impostor.
- **Enrollment token.** Made by a user with `servers.manage` (`fleet.CreateToken`): 24 random bytes, shown once, stored only as a SHA-256 hash, valid for one hour by default (`TokenTTL`; the API takes a `ttl` from 1 minute to 7 days), **single use**. It can be listed (id, name, creator, expiry, never the secret: `GET /api/enrollment-tokens`) and cancelled (`DELETE /api/enrollment-tokens/{id}`) until it is used. Enrolling checks the token, signs the certificate, and only then deletes the token and inserts the agent in one transaction, so a malformed request or a database error leaves the token usable and two requests with the same token cannot both enroll. Wrong tokens count against a limit of 10 per 15 minutes per address (`maxFailures`, `failWindow`). Every unknown, expired or used token gets the same answer (`ErrInvalidToken`).
- **Client certificate.** The agent makes its own ECDSA key and sends a certificate request; the key never leaves the machine. The hub **ignores the subject** of the request, picks the agent id and signs a certificate whose common name is that id and whose **kind** is `agent` (`CA.SignClient`, see *Certificate kinds* below). It is valid for **5 years** (`ClientValidity`). **Renewal (#128):** in the last year (365 days) the agent sends a certificate request for the key it already holds in `RenewCertificate`, on the mTLS connection it has; the hub (`fleet.Renew`) answers with a new certificate for the same id when at most 400 days are left, puts the new serial in `agents.cert_serial` and keeps the old one in `cert_prev_serial` for 7 days or until the agent connects with the new one (migration 0022). The agent replaces `agent.crt` with a rename, presents the new certificate at its next connection (`GetClientCertificate`), and checks every 12 hours. See *Agent certificate renewal* in `docs/decisions.md`.
- **Certificate kinds (#316).** Every certificate the CA issues says what it is for, as one URI in its subject alternative names: `regulus:agent:<id>` for an agent (the id is also the common name), `regulus:hub` for the listener certificate; `regulus:device:<id>` is reserved for Regulus Access and issued by nothing yet (`internal/pki/kind.go`). The agent listener accepts only `agent` (`pki.AgentIdentity`, checked in `requireAgent` before the id is looked at); a certificate of another kind, of an unknown kind, with two kinds, or whose URI and common name disagree is refused with `PermissionDenied`. Agents refuse a listener certificate that carries a kind other than `hub`. **Legacy:** an agent certificate from a hub before #316 has no `regulus:` URI; one with the organization `Regulus agent` and no such URI is still accepted as an agent (`Identity.Legacy`), until renewal (#128) re-issues it or it ends (at most five years). A listener certificate without a kind is accepted for the same reason (an agent updated before its hub).
- **Identity.** On every stream the hub reads the agent id and certificate serial number from the verified certificate, never from what the agent says, and refuses any certificate that is not of kind `agent` (see above), and calls `fleet.Authorize`: the agent must exist, not be revoked, and the serial must be the one issued for it (`authorizeAgent` in `internal/hub/agent_net.go`). `Enroll` is the only call that works without a certificate, and this is deny by default: a unary interceptor (`requireAgentUnary`) applies the same check to every unary call except the ones listed in `openUnaryMethods` (only `Enroll`), so a call added to `AgentService` later is protected without anyone remembering it. The TLS server asks for a client certificate "if given" and verifies it against the CA (`VerifyClientCertIfGiven`).
- **Revocation.** `fleet.Revoke` marks the agent in the database; the hub closes its connection; the agent can never connect again (`DELETE /api/agents/{id}`); the record stays, and an administrator can forget a revoked server (`POST /api/agents/{id}/forget`, [0652](decisions/fleet/agents/0652-forget-a-revoked-server.md)). There is no revocation list to distribute, because the hub checks the registry on every connection.
- **Registry.** Table `agents` (id, name, hostname, certificate serial and end, `last_seen`, revoked time…). `last_seen_at` and what an agent reports about itself are written by one goroutine of the hub (`internal/hub/seen.go`), never on the handshake: at connect and disconnect, every minute for the connected agents (so after a crash it is at most a minute old) and once more at shutdown before the database closes. The only database access of a connection is `Authorize`, a read bounded to 10 seconds; an established stream does no database I/O, so a database outage stops new connections, not the ones already open (#218). `internal/fleet` also records audit events (`agent_enrolled`, `agent_revoked`, …).

### Diagram: enrolling an agent

```mermaid
sequenceDiagram
    autonumber
    actor Admin
    participant Hub as Hub (fleet + pki)
    participant DB as SQLite
    participant Agent as Agent (new server)

    Admin->>Hub: POST /api/enrollment-tokens (servers.manage)
    Hub->>DB: store SHA-256 of a random token, expiry now + 1 h
    Hub-->>Admin: token (shown once) + CA fingerprint + agent port
    Admin->>Agent: regulus agent --hub --token --ca-fingerprint
    Agent->>Hub: TLS 1.3 connect, no client certificate
    Hub-->>Agent: server certificate + CA in the chain
    Note over Agent: accepts only if a CA in the chain has the pinned fingerprint
    Agent->>Agent: generate ECDSA key and certificate request
    Agent->>Hub: EnrollmentService.Enroll(token, request, system info, version)
    Hub->>DB: DELETE token WHERE hash and not expired (single use)
    Hub->>Hub: new agent id, CA signs client certificate (CN = id, 5 years)
    Hub->>DB: INSERT agent (id, certificate serial)
    Hub-->>Agent: agent id, client certificate, CA certificate
    Note over Agent: checks CA fingerprint and CN = id, saves key and certificate
    Agent->>Hub: AgentService.Connect with the client certificate
    Hub->>DB: Authorize(id, serial): exists, not revoked, same serial
    Agent->>Hub: Hello(version, system, protocol range)
    Hub-->>Agent: Welcome(protocol, heartbeat interval)
    Agent->>Hub: Heartbeat
    Hub-)DB: record last seen (later, by the presence writer; every minute while connected)
```

*Sources: `internal/fleet/fleet.go` (`CreateToken`, `Enroll`, `Authorize`), `internal/pki/pki.go` (`SignClient`, `ServerCertificate`), `internal/agent/remote.go` (`Enroll`, `Dial`), `internal/hub/agent_net.go`, `internal/hub/agents.go` (`Connect`). An order detail: a token is deleted before the request is checked, so a malformed request wastes the token (`fleet.go` comment).*

## 4. Humans and access

Everything is in `internal/auth`. *Implemented.*

- **Accounts.** Local, in the database; no email. On first start with no accounts the hub logs a one-time **setup token**; the dashboard asks for it with the first admin's username and password. The token is regenerated at each start until an admin exists.
- **Passwords** are hashed with argon2id (`password.go`), 10 to 128 characters.
- **Sessions** last 7 days (`SessionTTL`); the database stores only the SHA-256 of the token; the cookie is `HttpOnly`, `SameSite=Lax`, and `Secure` over HTTPS. Everything under `/api/` except `/api/auth/*` needs a login.
- **Rate limit** on failed logins, reset tokens and two-factor codes: 10 per 15 minutes per client address (`maxFailures`, `failureWindow`). Behind a reverse proxy set `trusted_proxies`, or all clients share the proxy's address (see [authentication](authentication.md)).
- **Roles and permissions.** A user has a role; a role is a set of named permissions (`servers.read`, `servers.manage`, `layout.edit`, `users.manage`, `roles.manage`, `audit.read`, `inventory.read`, `core.update`). Endpoints check permissions, not role names. Built-in roles: `admin`, `operator`, `viewer`; custom roles are stored in the `roles` tables (`permissions.go`, `roles.go`). **"Role" here is a different thing from the node role of section 1.**
- **Two-factor (TOTP).** Optional per user, or required by policy; ten single-use recovery codes stored as hashes. The TOTP secrets are encrypted with AES-256-GCM under a key derived (HKDF) from `secret.key` in the data directory (`secret.go`). Without `secret.key` two-factor is unavailable (`ErrTwoFactorUnavailable`). A copy of the database alone does not reveal the secrets, so back up both.
- **Reset of lost credentials.** An admin makes a one-time reset link (token hashed, valid one hour). If the admin is locked out, `regulus hub reset-admin` on the machine does the same; access to the data directory is the proof of ownership.
- **Browser security headers** (`internal/hub/headers.go`) on every response: `Content-Security-Policy` (`default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'`), `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, and `Strict-Transport-Security` over HTTPS. The dashboard therefore cannot be framed, runs only its own script and loads nothing from another site; an inline script, an inline `<style>` or a font or script from a CDN is blocked (React `style={{...}}` is fine: it goes through the CSSOM).
- **Audit log.** Table `audit_log`, kept 90 days and pruned once an hour by `auth.Service.Run`, not on every insert; failed logins and invalid enrollment tokens (anyone can cause them) keep only the newest 5,000, so a flood cannot push out the history of user and role changes; agent enrollment and update events go there too.
- **Passkeys** (WebAuthn) are **planned** (#50).

Agents do not use any of this: they authenticate with client certificates (section 3).

## 5. Data

**Which databases.** **SQLite** (default; `modernc.org/sqlite`, pure Go) and **PostgreSQL** (`pgx`, pure Go, so the binary stays static), selected by `database.type` (#122). `internal/storage` is the one place that knows the dialect: it opens the right backend, wraps the PostgreSQL connection so the `?` placeholders used by every query become `$1, $2, ...` (`storage.Rebind`), keeps one migration directory per backend, and exposes `Check` (used by `regulus db check`) and `IsUniqueViolation`. The other packages receive a `*sql.DB` and do not care. The hub opens it with `storage.OpenHub`, which on SQLite gives one connection that writes and a pool of 4 read-only connections for plain reads (the session check, the lists, `Authorize`), so reads do not queue behind a write (#219). The installer choice is #123; moving data between backends is `storage.Copy` (one verified transaction) driven by `internal/dbmigrate`: from `regulus db migrate`/`db switch` with the hub stopped, or inside the running hub (`/api/database/migration`, Settings → Database, the console) in a maintenance mode that refuses changes and sends the agents away until the switch (#124). Details, settings and prerequisites: [Database](database.md).

```mermaid
flowchart LR
    Hub[hub, auth, fleet, update] -->|"*sql.DB, ? placeholders"| S[internal/storage]
    S -->|"database.type sqlite"| L[("regulus.db")]
    S -->|"database.type postgres, Rebind"| P[("PostgreSQL")]
    K["secret.key and pki in data_dir"] -.stays on the hub's disk.- Hub
```

**Migrations.** `internal/storage/migrations/0001` to `0010`, embedded in the binary, applied in order at startup and recorded:

| Migration | Adds |
|---|---|
| 0001 | `settings` |
| 0002 | `users`, `sessions` |
| 0003 | `dashboard_layouts` (per user) |
| 0004 | `audit_log` |
| 0005 | `password_resets` |
| 0006 | `enrollment_tokens`, `agents` |
| 0007 | agent presence (columns on `agents`) |
| 0008 | `user_totp`, `recovery_codes`, `pending_logins` |
| 0009 | `roles`, `role_permissions` (recreates `users`) |
| 0010 | `agents.cert_not_after`, the end of each agent's certificate (#245) |

**The data directory** (`data_dir`; `/var/lib/regulus` with the package, `data` by default):

| Path | What | Sensitivity |
|---|---|---|
| `regulus.db` | everything in the tables above | contains hashes and encrypted TOTP secrets |
| `secret.key` | master secret for TOTP encryption; created at first start | owner-only; **back up with the database** |
| `pki/ca.crt`, `pki/ca.key` | the CA | `ca.key` owner-only; whoever has it can issue agent certificates |
| `hub.lock` | held locked (`flock`) by the running hub, with its process id inside; a second hub on the same directory refuses to start (#217) | none; never delete it while a hub runs |
| `regulus.sock` | Unix socket for local tools (console, `regulus status`), mode `0600`, owner = the user running the hub | no login; file permissions are the proof |
| `updates/` | downloaded, verified releases | |
| `tuf/` | cache of the Sigstore trusted root | |
| `update-apply/` | request/result files exchanged with the root update helper | |
| `plugin-apply/`, `plugin-store/` | request/result files exchanged with the root plugin helper (`regulus plugin-apply`), and the package, signed index and signature the hub staged for it (removed when the request ends) | |
| `running.json` | version and start time of the hub, written each time it starts serving; the update helper reads it when `regulus.sock` cannot be reached (#312) | |

### Persistent metrics history (#387, #405: storage, flush and pruning; #416: the API and the longer chart ranges)

Originally the history was **in memory for one hour** and was lost at every restart, including the restart of an update. Persistent storage (#405, #416) keeps more, on both database backends, without making the live path slower. The raw reports and the one-hour charts do not change.

- **Two stored tiers of buckets, no raw reports.** The hub already averages reports into buckets of a `step` (#320). It now also writes the *completed* buckets to the database: a **1-minute** tier (default retention **3 days**) and a **15-minute** tier (default **90 days**), both settings. A bucket row holds the series a chart needs: CPU, load 1, memory and swap in use, network receive and send rates, the highest disk usage of the server, and the number of reports it averaged. Per-disk history (SMART, bytes written) is **not** here: it has its own tables (#149).
- **One write a minute.** The hub keeps the minute being filled in memory and, when it completes, writes the buckets of **all agents in one transaction** (a batch insert). That is one write transaction a minute whatever the number of agents, which a single SQLite writer (#219) takes easily; the 15-minute tier is written from the 1-minute buckets, not from the reports.
- **Size.** About 100 bytes a row with its index. For 200 agents: the 1-minute tier is 200 × 1,440 × 3 ≈ 860,000 rows (≈ 90 MB), the 15-minute tier 200 × 96 × 90 ≈ 1.7 million rows (≈ 170 MB); ten servers are about 13 MB. The sizes are in `docs/database.md` when it is implemented, with the retention settings.
- **Implementation (#405).** Table `metric_buckets` (`agent_id`, `tier` 1 or 15, `start` in Unix seconds, `samples`, `cpu`, `load1`, `mem_used`, `mem_total`, `swap_used`, `swap_total`, `rx_bps`, `tx_bps`, `disk_pct`), migration 0018 on both backends, `internal/hub/history.go`. The network rates are the sum over the physical interfaces (the rule of the dashboard) and `disk_pct` is the fullest file system; both are null when no report had them. A 15-minute bucket is made in the same transaction that completes its window, with an `INSERT ... SELECT` over the 1-minute rows, weighted by the reports of each minute, so a restart in the middle of a window loses nothing; only the minute that was open when the hub stopped is lost. A flush that fails keeps its buckets for the next minute (at most 200,000; the oldest go first). The timers run only in the hub that holds the lock (#356).
- **Pruning** is a batched `DELETE` of the rows older than the retention, once an hour, a few thousand rows at a time, like the audit log (#200). A retention of `0` for a tier turns it off.
- **Time.** The hub keeps stamping a live report with the time it **received** it. `collected_at` from the agent is used only for a replayed report (#334, `internal/hub/replay.go`), moved by the agent's clock offset (the hub's time minus the `sent_at` of the agent's last heartbeat, when they differ by more than 2 s), and only when the result is within the replay window (1 hour) and before the minute the agent's session started, so never in the future and never in a minute of live reports of this session.
- **Replay after an outage (#334).** The `Welcome` of a hub whose stored history is on carries `replay_window`; only then does the agent keep a ring of reports (those collected without a session, and those it sent in the last 3 minutes); the agent keeps the window in its data directory (`replay-window`, #934), so one restarted during an outage still collects and send it again on the next session, flagged `replayed`. The hub puts a replayed report only into the stored history: never into the hour in memory, the server's current state, the alerts or the disks, and not against the report rate limit (it has its own: 1,000 per stream, 100 a second). Replayed reports make minutes of their own, which never replace a live minute: the live buckets of a batch are written first and the `INSERT ... ON CONFLICT DO NOTHING` keeps the row that is there, so a minute sent twice is also kept once. A 15-minute window that was already made when replayed minutes for it are written is made again from its 1-minute rows in the same transaction (delete and insert, per agent and window), unless the window is older than the 1-minute rows are surely kept (then it keeps what it had). A replayed minute stays open 10 s after its last report, so a flush in the middle of a burst does not split it.
- **API (done in #416, `internal/hub/history_query.go`).** `GET /api/agents/{id}/metrics` gets `from` and `to` (it does not combine them with `since`). The hub picks the source from `step`: under one minute from memory (as now), from one minute the 1-minute tier, from fifteen minutes the 15-minute tier (a coarser tier when the range needs it), and refuses a request that would return more than **1,000 points**. Nothing is downloaded that the chart cannot draw.
- **Dashboard (done in #416).** The range choice offers 10 minutes (the live stream), 1 hour, 24 hours, 7 days and 90 days, the last ones from the stored tiers; the choice is loaded once and refreshed once per bucket, as the one-hour chart is now. A range beyond what is retained says so on the chart.
- **Restart.** Nothing is read back into memory at start: the charts of the stored ranges read the database, and the last hour of the live ranges fills again from the first reports.
- **Backup and migration.** This is the largest table. The backup of #253 leaves it out by default (it can be rebuilt by waiting, and nothing depends on it); the move between databases of #124 copies it in full, in the same transaction as the rest.

**In memory only** (lost on hub restart): the live metrics of the last hour (the stored tiers above are in the database), the list of connected agents and their sessions, the rollout state, the broker of live events, the memory of refused agents.

On an agent, the data directory (`/var/lib/regulus-agent` with the package) holds the agent's key, certificate and the CA certificate (`internal/agent/remote.go` `Credentials.save`), plus `updates/` and `update-apply/` when self-update is on.

### Diagram: what is stored where

```mermaid
flowchart TB
    subgraph HUBD ["Hub: data_dir"]
        DBF[("regulus.db<br/>users, sessions, roles, audit_log,<br/>agents, enrollment_tokens, layouts, settings,<br/>user_totp, recovery_codes")]
        SK["secret.key"]
        CAK["pki/ca.key + ca.crt"]
        SOCK["regulus.sock"]
    end
    subgraph MEM ["Hub: memory only"]
        M1["metrics, last hour"]
        M2["connected agents"]
        M3["rollout state"]
    end
    subgraph AGD ["Agent: its data directory"]
        AK["agent key (never leaves)"]
        AC["client certificate + CA certificate"]
    end
    SK -- "HKDF, AES-256-GCM" --> DBF
    CAK -- "signs" --> AC
    DBF -- "argon2id hashes: passwords<br/>SHA-256 hashes: session, reset, enrollment tokens, recovery codes" --> DBF
    AC -. "serial must match agents.cert_serial" .-> DBF
```

*Sources: `internal/auth/secret.go`, `internal/auth/password.go`, `internal/pki/pki.go`, `internal/fleet/fleet.go`, `internal/storage/migrations`.*

## 6. Updates

*Implemented; **unverified on a real system** (#81).* The goal is "install once": after the first installation nothing is installed by hand ([`docs/decisions/updates/rollout/2026-11-28-updates.md`](decisions/updates/rollout/2026-11-28-updates.md), "Updates").

1. **Finding releases** (`internal/update`: `source.go`, `manager.go`). The hub reads the GitHub Releases of this repository without a token, every 6 hours by default (`updates.check_every`, #686), a minute after start for the first time. Channel: `stable`, `beta` or `alpha`. A development build never asks.
2. **Mode** (`manager.go`, `Mode`): `manual` (only tell), `download` (download and verify, wait for an administrator; **the default**), `automatic` (install inside a maintenance window). Settings need `core.update`.
3. **Verification** (`signature.go`, `stage.go`). First the Sigstore signature of `checksums.txt` is checked in-process (certificate must name this repository's release workflow at the release tag, issued by GitHub Actions, with a transparency log entry); then the archive's SHA-256 is compared with the list. A release that fails is deleted. The trusted root is fetched from Sigstore's TUF repository into `tuf/`, with a snapshot built into the binary as fallback.
4. **Installing on the hub** (`apply.go`, `installer.go`). The hub runs as the unprivileged user `regulus`. It writes a request that names only a version into `update-apply/`; a systemd path unit (`regulus-update.path`) starts `regulus update-apply` as root, which checks everything **again** itself, refuses a version that is not newer, replaces `/usr/bin/regulus` and restarts the hub, keeping the old binary. It then waits up to 90 s for the service to be healthy and report the new version, stable for 15 s (`HealthTimeout`, `Stable`); if not, it puts the old binary back (`rolled_back`). An update that the helper could not finish (killed, or a power cut) is settled afterwards, at the latest when the machine starts and before the hub runs unchecked: see [Updates](updates.md), "If the power is cut in the middle" (**unverified** on a real machine, #240).
5. **Rolling out to agents** (`internal/hub/rollout.go`, `internal/agent/update.go`). An administrator (or the automatic mode) starts a rollout of the connected, older, Linux, non-built-in agents, in waves of N at a time, stopping at the first failure. For each agent the hub sends `ApplyUpdate`; the agent fetches `checksums.txt`, its signature and **its own platform's archive from the hub** over its existing mTLS connection (`FetchUpdate`), verifies them, and leaves a request for **its own** root helper (`regulus-agent-update.path`). The agent is healthy when it **connects again with the new version**; otherwise its helper rolls back.

### Diagram: update rollout with rollback

```mermaid
sequenceDiagram
    autonumber
    actor Admin
    participant Hub
    participant GH as GitHub Releases
    participant Ag as Agent
    participant Helper as Agent root helper (systemd path unit)

    Hub->>GH: list releases (every 6 h)
    Hub->>GH: download checksums.txt, signature, archives
    Hub->>Hub: verify Sigstore signature, then SHA-256
    Admin->>Hub: POST /api/updates/rollout (wave size)
    loop each wave, stop at the first failure
        Hub->>Ag: Command ApplyUpdate(version, archive, sha256)
        Ag->>Hub: FetchUpdate: checksums.txt, signature, archive
        Ag->>Ag: verify signature and checksum
        Ag->>Helper: write request (version only) to update-apply/
        Ag-->>Hub: CommandResult success = handed over
        Helper->>Helper: re-verify as root, keep previous binary, replace, restart
        alt new agent connects with the new version within 90 s
            Ag->>Hub: Hello(version = target)
            Hub->>Hub: agent marked updated, next wave
        else it does not come back healthy
            Helper->>Helper: put the previous binary back, restart
            Hub->>Hub: agent marked failed, remaining agents skipped
        end
    end
```

*Sources: `internal/hub/rollout.go` (states `offered`, `installing`, `updated`, `failed`, `skipped`; `WaveSize`; `returnTimeout` 10 minutes), `internal/agent/update.go`, `internal/update/installer.go`, `packaging/regulus-agent-update.path`. The helper's own checks are the same code as the hub's (`regulus update-apply`). The hub's own update follows steps 1 to 4 with the hub as the restarted process.*

## 7. Interfaces

| Interface | Where | Notes |
|---|---|---|
| **Dashboard** | `dashboard/` (Vite + React + TypeScript), embedded by `internal/webui`; served by the hub on `listen` (default `127.0.0.1:8080`, plain HTTP; HTTPS with `tls_cert` and `tls_key`) | Widgets are registered in `dashboard/src/widgets/` with `registerWidget`. The layout is saved per user via `/api/layout`. |
| **HTTP API** | `internal/hub/api.go` and friends; described in `internal/hub/openapi.yaml`, served at `/api/openapi.yaml`; a test keeps the file in step with the routes | Needs a login except `/api/auth/*`, `/healthz`, `/api/database` and the dashboard files. |
| **Live stream** | `GET /api/stream`, a WebSocket (`internal/hub/stream.go`, `events.go`) | Sends a `snapshot`, then `agent.connected`, `agent.disconnected`, `agent.heartbeat`, `agent.metrics`. Needs the session cookie, refuses other origins, disconnects slow readers. The session and the `servers.read` permission are checked again every 30 seconds: logging out, disabling the account, a new password or a role that loses the permission close the stream (policy violation, "session ended"). One user has at most 16 streams open; one more is refused with 429. |
| **Agent listener** | `agent_listen` (for example `:8443`), gRPC over TLS | **Off by default.** Open the port only towards managed servers. |
| **Local socket** | `<data_dir>/regulus.sock` (`internal/localstatus`) | Used by the console and `regulus status`; no login. |

There is no TLS on the dashboard port; put a reverse proxy in front outside a trusted network.

## 8. Startup and lifecycle

**Hub** (`regulus hub`, `cmd/regulus/main.go` then `internal/hub/hub.go`):

1. Load the configuration: defaults, then the YAML file, then environment variables, then flags (`internal/config`).
2. `hub.New`: lock the data directory (`hub.lock`; a second hub fails here); open the database and apply migrations (`storage.OpenHub`, which on PostgreSQL first takes the "active hub" advisory lock); load or create `secret.key`; create the account service; load or create the CA in `pki/`; create the fleet service, the agent service and the in-process transport; create the update manager and stager.
3. `Hub.Serve`: register the agent service on the in-process transport; if `agent_listen` is set, start the network listener (a new hub certificate is made now); if `builtin_agent` is true, start the built-in agent; start the local socket; start the rollout timer (every 5 minutes it checks whether the automatic mode should roll out) and the update manager loop; finally serve HTTP.
4. On cancel (SIGINT/SIGTERM) the HTTP server shuts down gracefully; agent streams are stopped abruptly because they are long-lived.

**Agent** (`regulus agent`): load the saved credentials, or enroll if a token was given; dial the hub; `agent.Run` sends `Hello`, then heartbeats and metrics. A version refusal does not stop it: it retries every few seconds. A revoked agent stops for good. gRPC re-makes a dropped connection.

**What survives a restart.** The database, `secret.key`, the CA and the agent credentials do. The metrics history, the list of connected agents (they reconnect) and rollout state do not. Sessions survive, because they are in the database.

## 9. Packaging and deployment

`install.sh` and the `.deb` / `.rpm` / `tar.gz` built by GoReleaser from `.github/workflows/release.yml` install `/usr/bin/regulus`, the systemd units (`packaging/`), `/etc/regulus/config.yaml`, and the service user `regulus`. `install.sh --role agent --hub … --token … --ca-fingerprint …` sets up an agent. The user-facing steps are in [installation.md](installation.md). *Unverified on a real Ubuntu system (#81).*

## 10. What does not exist yet

- **Plugins**: the manifest and the runtime exist (#19): an agent or a hub with `plugins_dir` runs plugins as separate processes, checks and restarts them, and their state is in `GET /api/plugins` and the console (`internal/plugin`, `internal/hub/plugins.go`, [Plugins](plugins/README.md)). **Unverified** on a real server. The dashboard has a Plugins page, updated from the live stream (#319). Not yet: what a plugin can do beyond proving it runs, installing and updating them (#20), widgets (#21).
- **Containers** and workload management: not started (#113).
- **Hub redundancy, promotion and failover**: designed in the issues of epic #103, not implemented. In particular **the hub address list and the term (epoch) concept do not exist anywhere in the code** (checked with `grep` on 2026-10-29), so nothing on this page about connections to "the hub" assumes more than one.
- **PostgreSQL on a real machine**: it works through configuration (#122) and the data moves between the backends (#124), but neither has run on a real VM yet (#81).
- **Agent certificate renewal**: not implemented (see section 3).
- **Server inventory** (#62) and **AI Support** (#63): designs only.
- **Protection** (#759): only the detection is built (#762, not run on a real machine). It is a page and a function, not a component. Where its parts sit or would sit: the **collectors** are in the agent, one per protection manager, read without privilege where the agent can and through the unified root helper (a closed list, read operations at the lowest level) where it cannot, and arrive in the heartbeat as one add-only field, `Heartbeat.managers` (`internal/protection`, only where the node's configuration has `protection: true`; an older agent sends nothing and is shown as "not reported"); the **hub** stores the latest states per server in `protection_states` and will hold the findings; the **Protection page** (dashboard) and `regulus protection` (console) read them from the hub's API. Changing state (a ban, a scan of named paths, a re-baseline) is a named operation of the root helper, never a path or a command in the request. Which side computes the posture score is open ([decision](decisions/ecosystem/managers/0759-managers-protection.md), [managers](managers-and-apps.md#protection-759)).

## Code map

For a reading map of the biggest files, see [code-map.md](code-map.md).

| Path | Responsibility |
|---|---|
| `cmd/regulus` | the single executable; chooses the role by subcommand |
| `internal/config` | configuration (defaults, YAML file, environment, flags) and the editable settings |
| `internal/console` | interactive console (Bubble Tea) and the plain-text/JSON status and settings output |
| `internal/localstatus` | the Unix socket where a running hub reports to local tools |
| `internal/logging` | structured logging |
| `internal/storage` | SQLite and PostgreSQL backends, migrations, `Check`; `storagetest` opens a test database on either |
| `internal/auth` | local accounts, roles, sessions, two-factor, reset, and the HTTP login endpoints |
| `internal/pki` | the hub's certificate authority, agent keys, fingerprint pinning |
| `internal/publicnet` | reading an address that comes from outside (image registries, app screenshots): public addresses only, https redirects, timeout |
| `internal/fleet` | enrollment tokens, the registry of remote agents, revocation |
| `internal/hub` | the hub: HTTP server and API, agent service, live stream, rollout |
| `internal/update` | finding releases, the download cache and its checks, installing with a rollback (hub and agent) |
| `internal/agent` | agent runtime (client side of the contract), metrics collector, remote enrollment; also the built-in agent |
| `internal/capability` | draft model of agent capabilities, permissions and presets (#168 to #170); not wired to anything yet |
| `internal/protocol` | protocol version of the agent–hub contract |
| `internal/inproc` | in-memory gRPC transport (built-in agent) |
| `internal/nodeaccess` | `regulus node-access`: turns SSH access for the dashboard terminal on or off on this node (account, key, sshd drop-in, sudoers, handoff file) |
| `internal/hostsync` | what an update leaves to do outside the executable (`regulus host-sync`, as root), including the files of SSH access where it is on |
| `internal/gen` | generated Go code for `proto/` (do not edit), except the plugin contract |
| `sdk` | the public Go module for plugins (`github.com/Stellatinus/Regulus/sdk`): the SDK and the generated plugin contract; its own `go.mod` |
| `internal/webui` | embeds the compiled dashboard |
| `dashboard` | React + TypeScript dashboard |
| `packaging` | systemd units, default config, maintainer scripts, `install.sh` |
| `proto` | Protobuf contract between agents and the hub |
| `docs` | this page, design decisions, the plugin design draft |

## Gaps found while writing this page

- Agent certificate renewal (5-year certificates): done in #128, see the client certificate above and `docs/decisions.md`.
- The README claimed PostgreSQL support that did not exist; corrected in the same pull request as this page.
- The README's code map omitted `internal/pki` and `internal/fleet`; this page has the complete map and the README's copy was removed in #117.
