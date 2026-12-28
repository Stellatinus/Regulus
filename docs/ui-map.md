# Hub WebUI & TUI Map and Humanization Audit

Complete reference map of every screen, route, tab, modal, and command in the **WebUI** (`dashboard/src/`) and **TUI** (`internal/console/`, `cmd/regulus/`), maintained to prevent duplicate screens or terminology drift and to serve as the skeleton for the Regulus Wiki (#1349, UX-1, UX-4, UX-5).

## 1. WebUI Map (`dashboard/src/`)

Routing is hash-based (`dashboard/src/route.ts`) so the embedded hub serves one `index.html`.

### Top-level routes

| Hash route | Component | Permission gate | Purpose |
|---|---|---|---|
| `#/` | Overview / Home (`App.tsx`) | Signed-in user | Fleet summary, node cards, active alerts, hub health |
| `#/servers` | `NodesPage` (`nodes/`) | `servers.read` | Fleet list, add-server enrollment modal, node status |
| `#/servers/<id>[/<tab>]` | `NodeWindow` (`nodes/NodeWindow.tsx`) | `servers.read` | Per-node workspace (tabs below) |
| `#/disks` | `DisksPage` (`disks/`) | `inventory.read` | Physical disks, SMART health, disk moves, lifecycle |
| `#/plugins` (`#/plugins/store`) | `ServicesPage` (`ServicesPage.tsx`) | `plugins.manage` / `apps.manage` | Installed plugins & apps (`installed`), Store (`store`) |
| `#/automations` | `AutomationsPage` (`automations/`) | `automations.read` | Automations list, visual designer, run history |
| `#/users` | `UsersPage` (`users/`) | `users.read` | Users, roles, API tokens, audit log |
| `#/updates` | `UpdatesPage` (`updates/`) | `core.update` | Hub & agent versions, rollouts, host unit repair |
| `#/account` | `AccountTab` (`settings/AccountTab.tsx`) | Signed-in user | Personal profile, password, 2FA, passkeys |
| `#/settings[/<tab>]` | `SettingsPage` (`SettingsPage.tsx`) | Varies by tab | Personal & system settings (tabs below) |
| `#/reset/<token>` | Password reset flow | Public (token) | One-time password reset |
| `#/components` | Component gallery | Dev only (`import.meta.env.DEV`) | Design-system component preview (UX-4) |

### Node window tabs (`#/servers/<id>/<tab>`)

| Tab | Hash suffix | Permission | Purpose |
|---|---|---|---|
| General | *(default)* | `servers.read` | CPU/memory/disk/network metrics, power, node type, units |
| Plugin tabs | `<node_tab.id>` | `plugin.node_tab.permission` | Sandboxed iframe (`PluginFrame`) for plugins with `node_tab` |
| Inventory | `inventory` | `inventory.system` | Hardware, OS, packages (`apt`), system units |
| Terminal | `terminal` | `terminal.open` | Interactive WebSocket PTY + quick commands |
| Files | `files` | `files.read` | Remote file browser |

### Settings tabs (`#/settings/<tab>`)

| Group | Tab | Permission |
|---|---|---|
| Personal | `account`, `timezone`, `appearance`, `lab` | Signed-in user |
| Personal | `api` | `tokens.create` |
| System | `features`, `network`, `database`, `metrics` | `settings.view` |
| System | `security`, `backup`, `updates`, `install` | `settings.view` / `backup.create` / `core.update` |
| System | `notifications` | `alerts.manage` |

### Admin / Users tabs (`#/users/<tab>`)

| Tab | Hash | Permission | Purpose |
|---|---|---|---|
| Accounts | `#/users` *(default)* | `users.manage` | Create, edit, disable, and reset user accounts |
| Roles | `#/users/roles` | `roles.manage` | Manage roles and permission grants |
| Security | `#/users/security` | `users.manage` | Two-factor and passkey policy for accounts |
| Activity | `#/users/activity` | `audit.read` | Audit log viewer |

### Key Modals & Dialogs

- **Enrollment modal** (`#/servers`): token creation, `install.sh --role agent` snippet.
- **Step-up re-authentication dialog** (`reauth`): password / 2FA / passkey prompt before sensitive actions (SEC-4).
- **Plugin Activity & Grants dialog** (`#/plugins`): Host API call counters, external effects with undo, folder grants approval (`#1127`, `#1128`).
- **Plugin / App removal dialog** (`#/plugins`, `#/servers/<id>`): confirmation; an app can also delete its data with a typed confirmation (ECO-5, UX-7). A plugin's data can be deleted only through the API (`delete_data`).
- **App install / custom compose dialog** (`#/plugins/store`): settings form, instance name override on collision (`#1362`).

---

## 2. TUI & CLI Map (`internal/console/`, `cmd/regulus/`)

### Interactive Console (`regulus console`)

5-tab Bubble Tea application (`internal/console/tui.go`), navigable via `Tab`/`Shift+Tab`, `←`/`→`, `h`/`l`, or keys `1`–`5`:

| Key | Tab | Purpose |
|---|---|---|
| `1` | `Status` | Hub & agent connection summary, active alerts, version, pure-hub/redundancy state |
| `2` | `Settings` | View/edit emergency/override configuration values (`config.yaml` / DB settings) |
| `3` | `Logs` | Live-following journal/log viewer |
| `4` | `Health` | Self-check diagnostics, database state, unit health |
| `5` | `Actions` | Guided administrative actions (database move `dbmove.go`, SSH access `sshaccess.go`, certs `certs.go`) |

### Non-interactive Console & CLI Subcommands (`cmd/regulus/main.go`)

- **Core:** `hub`, `agent`, `console` (`path|list|get|set`), `status`, `config`, `doctor`
- **Data & Recovery:** `db`, `backup`, `restore`, `promote`
- **Host & Updates:** `host-sync`, `update-apply`, `root-helper`, `setup-network`, `node-access`, `verify-release`
- **Validators (ECO-1):** `plugin check`, `app check`, `app map`, `automation check`
- **Root Helpers (internal):** `plugin-apply`, `apt-apply`, `apps-apply`, `power-apply`, `smart-read`

---

## 3. Humanization Audit Summary (#1349)

Walked all WebUI route groups, Settings/Node tabs, and TUI screens against `UX-1` (EN/IT parity), `UX-4` (components first), and `UX-5` (design reference):

1. **Navigation & route clarity:** Every WebUI page and tab maps 1:1 to a single hash route in `dashboard/src/route.ts`; no duplicate pages exist for plugins/apps (`#/plugins` + `#/plugins/store`) or settings (`#/settings/<tab>`).
2. **TUI parity:** Bilingual strings in `internal/console/strings.go` and `strings_it.go` cover all 5 tabs and modal actions without duplicate flows.
3. **Wiki readiness:** This map serves as the canonical index for the Regulus Wiki (#987) and future UI additions must update the corresponding table row here.
