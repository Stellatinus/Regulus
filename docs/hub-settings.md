# Hub settings from the dashboard (#483)

A hub has settings that today live only in its configuration file and environment ([configuration.md](configuration.md)): metrics and disk health intervals and retention, the Prometheus endpoint, log level and format, `public_url`, and the rest. This design lets an administrator with the right permission change the safe ones from the dashboard. The values set there live **in the hub's database**; the configuration file stays the defaults and the emergency override, and a value in the file wins. Some settings can lock the administrator out or break the database connection, so those stay **file or console only**. Settings whose change needs a hub restart show a banner with a **controlled restart** button. Critical settings use a **confirmation with automatic rollback**: after the change is applied, the administrator is signed out, must sign back in and confirm within 10 minutes, or the hub restores the previous value.

**Status:** design agreed by the maintainer on 2026-12-14 (comment on #483). **Nothing is built yet.** The decision is [0483-hub-settings-edited-dashboard](decisions/dashboard/behaviour/0483-hub-settings-edited-dashboard.md). It builds on the same storage and permission groundwork as the feature switches of #474 ([features decision](decisions/dashboard/behaviour/0474-feature-switches-plugins-apps-automations-kept-hub.md)) and follows the existing `agent_listen` control (#423), which already keeps its value in the database.

## 1. Where a value lives and which value wins

- **Precedence** (from weakest to strongest): built-in **defaults** < **database** (set from the dashboard) < **configuration file** < **environment variables** < **flags**. The rule of ARCH-9 holds literally: *what the dashboard edits lives in the hub database; the configuration file holds defaults and the emergency override, and a value set in the file wins*.
- **The file wins.** If a key is set in `config.yaml` (or the matching environment variable or flag), the dashboard shows that value **read-only** with its source (configuration file / environment) and the reason "set in the configuration file"; a `PUT` for it is refused with `409`, code `set_in_file`. To make the dashboard value effective, remove the line (or variable) and restart. A value set in the database is kept while the file lock is there, not deleted.
- **Console and CLI write the file.** `regulus config set <key> <value>` writes the configuration file (like the console's Settings), so it is the override and wins over the dashboard. The console shows `dashboard` as the source of a database value, as it already does for `agent_listen`. One function validates, sets and saves (ARCH-6, ARCH-7): the catalog, the validation (`config.Normalize` and the whole-config check), the API, the console and the dashboard read the same definitions; nothing is re-derived in the browser.
- **One catalog.** `internal/config.Settings()` is extended with the metadata each key needs: category, whether it may be edited from the dashboard, whether it needs a restart, whether it is **critical**, whether it is a **secret**, its unit and help. A key added to the configuration later must declare these; a key of an unknown name in an older or newer file is ignored with a warning as today (UPD-4).
- **Secrets are never shown** (SEC-6): a key marked secret returns only `set: true|false`, has no input in the dashboard and cannot be changed through the API. Today that is `database.password`, `prometheus.token`, `updates.github_token`; all come from the file or `/etc/regulus/regulus.env`.

## 2. What may be edited from the dashboard

The categories are the ones the dashboard already has in Settings ([dashboard.md](dashboard.md)): **Network and core**, **Database**, **Metrics and telemetry**; **Mesh updates** stays the Updates page and the feature switches stay in *Plugins, apps, automations* (#474).

| Category | Key(s) | From the dashboard | Restart | Critical |
|---|---|---|---|---|
| Network and core | `listen`, `tls_cert`, `tls_key`, `trusted_proxies`, `data_dir`, `plugins_dir` | **no** — file or console only | — | — |
| | `public_url` | yes | yes | **yes** (passkeys and origin) |
| | `builtin_agent` | yes | yes | no |
| | `log.level`, `log.format` | yes | yes | no |
| | `agent_listen` | its **dedicated existing control** in *Remote agents* (#423), not a free field of this form | already applies on its own flow | — |
| Database | `database.type`, `database.host`, `database.port`, `database.name`, `database.user`, `database.sslmode`, `database.sslrootcert`, `database.schema` | **no** — file or console only | — | — |
| | `database.password` | **no** — secret, never shown | — | — |
| | *Move to the other database* | the **separate guided flow** (#124, [database.md](database.md#moving-to-the-other-database)), unchanged, with `storage.migrate` | — | — |
| Metrics and telemetry | `metrics_interval`, `metrics_budget`, `disk_health_interval` | yes | yes | no |
| | `metrics_retention_1m`, `metrics_retention_15m`, `disk_health_retention` | yes | yes | **yes** (lowering or zero deletes stored history) |
| | `prometheus.enabled` | yes | yes | **yes** (it exposes `/metrics`) |
| | `prometheus.token` | **no** — secret, never shown | — | — |
| Mesh updates | update mode and channel | the Updates page, as today (database, `core.update`) | — | — |
| | `updates.check`, `updates.apply`, `updates.github_token` | **no** — file or console only (the installer owns the helper; turning checks off hides updates; the token is a secret) | — | — |

**Lockout and security keys are read-only in the dashboard** (maintainer): `listen`, `tls_cert`, `tls_key`, `data_dir`, `trusted_proxies`, the database connection and `plugins_dir` (it decides which code the hub runs). A wrong `listen`, certificate or database setting could leave nobody able to reach the hub; fixing it would need the shell, and a rollback over a broken connection would not be reachable. The dashboard shows the value and the command to change it.

**Every editable key applies after a hub restart in v1**: the hub reads its configuration at start. The save stores the new value, and the change becomes active when the hub service restarts. If a later implementation applies a key live, the key must be listed as such and use the same validation and audit; the default is restart.

**Invariant for editability:** a key editable from the dashboard must not stop the hub from starting and must not stop a password sign-in (passkeys may depend on `public_url`, password sign-in does not). This keeps the rollback path reachable and the hub recoverable through the dashboard.

## 3. Critical settings: confirm after signing in again, or roll back

The maintainer's rule: *after the administrator saves a change from the UI and it is applied, the administrator is logged out and asked to sign back in and confirm; if login and confirmation succeed, the change is kept, otherwise the hub rolls back to the previous configuration.*

- **Task stored on the hub** (shared database, SQLite and PostgreSQL, NODE-6): one row in `settings_change_tasks` per change set, with the actor, the changed key names, the previous values (needed for the rollback), the new values, the time, the state and the deadline. Only non-secret editable keys can be in a task. The rollback reads the stored previous values, never the browser.
- **Saving** (`PUT`): the hub validates all changes against the whole candidate configuration before writing; a bad value changes nothing. The new values and, for a critical key, the task are written in one transaction. The audit entry `settings_change_requested` names the keys only (SEC-12). The dashboard shows the **Restart required** banner.
- **Applying and the restart**: `Restart hub` on the banner calls `POST /api/settings/hub/restart` (`core.configure` + step-up). The hub ends all sessions of the administrator who saved a critical change, records `settings_restart_requested`, and asks the root helper to restart the hub service. A restart made another way (console, package update) has the same effect: at start the hub finds the pending task whose new values are now active.
- **After the restart**, the hub runs with the new values. The critical task becomes `awaiting_confirmation` with a **10-minute window** counted from the hub start (the window is a file-only key or a constant in v1; the implementation issue fixes it). The administrator signs in again; the dashboard shows a blocking confirmation dialog that lists the changed keys, their old and new values and the time left, with **Confirm** and **Roll back now**. The task's actor account is the one asked; the sign-in is the proof, no second step-up is needed.
  - **Confirm** → the task is `confirmed`, the value stays; audit `settings_change_confirmed`.
  - **Roll back now** → previous values restored; audit `settings_change_rolled_back` with reason `admin`.
  - **Not confirmed within the window** (the account cannot sign in, the browser is closed, the hub is unreachable) → the task expires: the hub restores the previous values in the database and records `settings_change_rolled_back` with reason `timeout`.
- **Rollback takes effect through the same restart**: because editable keys apply at start, the hub then asks the helper for one controlled restart of its own service so the previous values become active again. If the helper is unavailable, the database already holds the old values and the banner says that a restart is needed to finish the rollback; it never claims the old value is active when it is not (UX-2). If the change left the hub running but unreachable on the network, the file/console is the recovery path — another reason lockout keys are not editable here.
- **Normal (non-critical) settings** follow the same save → banner → controlled restart, without the logout, the confirmation dialog or the rollback.
- **Rolling back more than one change:** two critical change sets waiting at once are refused (`409`, `busy`) so a rollback restores a known previous configuration. A new save of the same key while its critical task is still unapplied updates that task's new value; once it is applied, the task must be confirmed or rolled back first.

## 4. The controlled hub restart

- **It restarts the hub service only** (`systemctl restart regulus`, or the equivalent under systemd), **not the machine**: different from restarting a node ([node-power.md](node-power.md), [node-commands.md](node-commands.md)). The dashboard briefly disconnects and reconnects by itself (existing live indicator).
- **Fixed helper operation** of the hub's root helper (ARCH-3, ARCH-4): one fixed name, no arguments chosen by the caller, it restarts only the hub's own unit and writes its result. It is refused while a hub update or a rollout is installing, during a database move's maintenance, or while another hub restart is pending (`409`, `busy`, or the existing code of that operation). One at a time.
- **Permission and audit:** `core.configure` (the permission introduced by #474, admin by default, given to no other role unless chosen) with step-up (SEC-4). Audit `settings_restart_requested`; the helper's result is recorded as `settings_restart_failed` if it could not restart; an API token cannot call it (no step-up).
- **Existing installations (UPD-1, UPD-6):** if the helper needs a unit or an entry that older installations lack, `host-sync` creates it idempotently after an update or through Repair on the Updates page, and never overrides a unit the administrator disabled. On an installation where the helper is missing, the banner says so with the command; a manual restart still applies the change (the confirmation/rollback timer still runs from the hub start).

## 5. API, live events, audit

All endpoints are behind the existing session or a scoped API token; errors use the hub's usual `{code, args}` shape (SEC-10).

| Method and path | What it does | Who |
|---|---|---|
| `GET /api/settings/hub` | the catalog with category, value, source (`default`, `database`, `file`, `environment`, `flag`), editable, locked reason, restart requirement, critical, secret and `set`; secrets have no value | `settings.view` |
| `PUT /api/settings/hub` | partial `{changes: {key: value}}`; validates the whole candidate; writes values and task; errors `400 setting_invalid`, `400 unknown_key`, `409 set_in_file`, `409 secret`, `409 busy` | `core.configure` **and step-up** |
| `POST /api/settings/hub/confirm` | confirms the caller's pending critical task; errors `404`/`409 task_expired` | the task's actor, signed in |
| `POST /api/settings/hub/rollback` | rolls back now the caller's critical task (another administrator with `core.configure` and step-up may also do it from Settings) | task actor or `core.configure` + step-up |
| `POST /api/settings/hub/restart` | controlled restart of the hub service | `core.configure` **and step-up** |

- **Live events** on the existing stream keep banners current without a reload: a restart is required, a critical task is waiting confirmation, a task was confirmed or rolled back.
- **Audit:** `settings_change_requested`, `settings_change_confirmed`, `settings_change_rolled_back` (reason `admin` or `timeout`), `settings_change_denied` (permission, step-up, locked key), `settings_restart_requested`, `settings_restart_failed`. The detail has key **names**, never values (SEC-12). The feature switches keep their own `features_changed` from #474; the storage table is the same.

## 6. Dashboard and console

- **Settings, Network and core / Database / Metrics and telemetry:** each row shows the label, the current value with its source badge, and for an editable key the right control (text, number with unit, select, switch) from the design system's components (UX-4), with the hint "Takes effect after the hub restarts" and the validation message in the page's language. A key locked by the file shows a lock tag and "Set in the configuration file"; a lockout key shows a lock tag and why it is changed from the file or the console (SEC-10: the API refuses anyway). A secret shows *set* / *not set* only. A person with `settings.view` but without `core.configure` sees everything read-only; without `settings.view` the categories are hidden (UX-3).
- **Save:** asks for the password (step-up dialog), shows a summary of the changed keys with old and new values, and warns for a critical key that the administrator will be signed out after the restart and must sign in again within 10 minutes to confirm, otherwise the change rolls back.
- **Restart required banner** at the top of Settings (visible to `core.configure`), listing the changed keys with **Restart hub** and **Later**; the restart button explains that the dashboard will be unavailable for a moment.
- **Critical confirmation dialog** after the next sign-in, with the changed keys, old and new values, the countdown and **Confirm** / **Roll back now**; it cannot be dismissed without choosing or letting the timer expire. If another administrator is signed in while a task waits, Settings shows that a change waits for its author's confirmation.
- **Database category:** the read-only connection facts and **Move to the other database** (#124) unchanged, guarded by `storage.migrate`.
- **Console:** shows the `dashboard` source for database values as for `agent_listen`; changing a key there writes the configuration file (the override) and says the file wins. The dashboard texts are in English and Italian (UX-1) and work at 390 px in dark and light.

## 7. Not decided here, and what must hold

- Exact wording, control widths and ordering inside each category: for the implementation, within V4.
- Whether any key becomes live-applied instead of restart-required (v1: none).
- The final value of the confirmation window (default 10 minutes) and its name if made configurable in the file only.
- The critical list above is the proposed starting set; a key is added or removed in the catalog and its decision, not in the dashboard code.

What must hold: the file always wins (ARCH-9); secrets never leave the hub (SEC-6); the hub enforces permissions, step-up and editability itself (SEC-10); audit names keys and never values (SEC-12); a pending change and its rollback survive a restart or failover (NODE-6); an existing installation keeps its behaviour after an update (UPD-6); no change is silently re-derived by a browser or a plugin (ARCH-7).

## Implementation issues (proposed, milestone M3)

1. **Settings catalog, store and API** — extend `internal/config.Settings()` with category/editable/restart/critical/secret metadata; settings table and `settings_change_tasks` on SQLite and PostgreSQL with migrations; precedence defaults < database < file < env < flags; `GET`/`PUT /api/settings/hub`, validation, `set_in_file`/`secret`/`setting_invalid`/`busy`, `core.configure`, step-up, audit names only; console shows `dashboard` source and writes the file. **Done when:** on a hub updated from the previous release all values and defaults are unchanged, a database value wins over the default, a file value wins over the database and the `PUT` is refused with `409 set_in_file`, a secret never appears in a response, an invalid value leaves every setting unchanged, and the audit detail contains no value.
2. **Controlled hub restart** — fixed helper operation restarting only the hub service, one at a time, refused during an update/rollout/database maintenance; `POST /api/settings/hub/restart` with `core.configure` + step-up and audit; `host-sync`/Repair for an existing installation missing the helper entry; no change to node power. **Done when:** on a real hub with the helper the hub restarts and the dashboard reconnects by itself, a restart during an update is refused, an operator is refused, and on a hub without the helper the banner gives the command.
3. **Confirmation with rollback** — task lifecycle at save, session invalidation at apply/restart, confirmation dialog window counted from hub start, confirm/rollback endpoints, automatic rollback on timeout, rollback through the same controlled restart, audit requested/confirmed/rolled_back/denied, refusal of two pending critical sets; tests with a fake clock on both database engines. **Done when:** a critical change is kept after sign-in + Confirm; with Roll back now the old value is stored and active after restart; without confirmation the old value is restored after 10 minutes and audited with reason `timeout`; the task survives a hub restart; a broken session or unreachable dashboard still ends in rollback.
4. **Dashboard editing** — rows per category with source badges, controls, lockout and secret rows, save summary with step-up, restart banner, critical confirmation dialog with countdown, read-only view for `settings.view` without `core.configure`, links to the database move and Updates page; English and Italian; dark and light; 390 px; keyboard. **Done when:** an admin edits metrics interval, restarts with the banner and sees the new value; a critical change signs them out, asks confirmation after sign-in and rolls back on timeout; a file-locked key cannot be edited in the page; a viewer sees no settings categories.
5. **`[Test]` on a real hub** — update an existing installation from the previous release, edit normal and critical settings, restart, confirm and let a rollback expire, with a configuration-file override; English and Italian. **Done when:** the lines are run and written in [verified-systems.md](verified-systems.md).

Everything above is design. Nothing was run (ENG-1).
