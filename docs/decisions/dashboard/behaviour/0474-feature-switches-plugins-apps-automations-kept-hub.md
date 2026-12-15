# Plugins, Apps and Automations are switches kept on the hub (#474)

- **Status:** decided
- **Issues:** #474
- **Date:** 2026-12-15 (approved by the maintainer 2026-12-14)
- **Principles:** ARCH-9, ARCH-6, SEC-1, SEC-4, SEC-10, SEC-12, NODE-6, UX-1, UX-2, UX-3, UPD-4, UPD-6, UPD-8, ECO-5, ENG-3, ENG-5
- **Answers:** the design asked by #474; it ends the browser-only switches named in #1054 (ARCH-9), and is the "hub-wide settings" item of #470

The maintainer approved on 2026-12-14 (comment on #474):

1. The switches live **on the hub, as one setting for the whole group**, not per user.
2. **Off stops the runtime and hides the dock entries, and keeps what is installed** (nothing is removed).
3. The API is guarded by the permission **`core.configure`**.

Nothing is built. Today the dashboard keeps the Automations switch in the browser (`regulus.feature.automations`) and the others the same way (decision [0494](0494-dashboard-front-end-batch-twelve-small-issues-one.md)); the hub knows nothing about them.

## 1. The setting

Three booleans, one per feature, stored in the hub database (the `settings` table, keys `feature.plugins`, `feature.apps`, `feature.automations`), so they are the same for everybody and survive a failover (NODE-6: replicated like every setting). **Defaults:** Plugins **on**, Apps **off**, Automations **off**, as the dashboard has them now.

**An existing installation keeps what it has (UPD-6).** The default is not applied blindly: the first time the hub reads a key that is absent it **writes** it once, `on` if anything of that kind is already installed or running (a plugin in the plugins folder, an installed app) and the default otherwise, so an update never turns off what an administrator uses. It is written once, never recomputed. An administrator's later choice is never overridden by an update or a repair.

**The configuration file wins (ARCH-9).** A value set in `config.yaml` (`features.plugins`, `features.apps`, `features.automations`, or the matching environment variables) overrides the database: the dashboard shows the switch locked with "set in the configuration file", and `PUT` for that key is refused (`409`, `set_in_file`). A key that is unknown in an older or newer file is ignored with a warning (UPD-4). Turning a feature off cannot lock anybody out, so it is not one of the settings that only the file or the console may change.

**Plugins can be on and still not run:** without `plugins_dir` the hub has nowhere to run them. The switch is then shown on, with the reason "no plugins folder is configured" (UX-2: never faking a state), and the same for Apps without a container runtime on any node.

## 2. The API and the permission

| Method and path | What it does | Who |
|---|---|---|
| `GET /api/settings/features` | `{plugins: {enabled, source}, apps: {…}, automations: {…}}`; `source` is `default`, `database` or `file`, and `reason` says why a feature that is on cannot run | any signed-in user: the dock of every person depends on it, and it holds three booleans, nothing sensitive |
| `PUT /api/settings/features` | a partial body (`{"apps": true}`); an unknown key is refused (SEC-1) | permission **`core.configure`**, with **step-up** |

- **`core.configure`** is a new permission, in the closed list (`internal/auth/permissions.go`), given to `admin` only by default (SEC-1: off until given), and listed in the permissions table of `docs/authentication.md`. It is the permission for what changes how the whole hub behaves; other settings of the hub may use it later. A custom role may be given it; `servers.manage` and `settings.view` do not include it.
- **Step-up and audit (SEC-4):** turning Plugins or Apps **on** puts third-party code or containers on the group's servers; turning any of them **off** stops running things. So every `PUT` needs a recent proof of the password (`auth.RequireStepUp`, listed in the table of `docs/authentication.md`) and writes one audit entry, `features_changed`, whose detail is the **names** of the switches changed (SEC-12), by whom.
- **One implementation (ARCH-6):** the operation is one function in the hub; the dashboard calls the API, the console (Settings, over its socket, actor `console`) and `regulus config set features.<name> <bool>` (the file's override) use the same function or the same file. A value is never re-derived in another place.
- The hub refuses on its own: a request to an endpoint of a feature that is off answers `409` with the code `feature_off`, whatever the interface shows (SEC-10).
- A switch is refused while something of that kind is **in the middle of a change** (a plugin being installed or updated, an app being installed): `409`, `busy`, so no half-state is left (ENG-5).

## 3. What "off" does

"Off **stops the runtime** and the **dock hides the entries**, while **installed items are kept**" (maintainer). For each feature:

| Feature | The runtime stops | Hidden | Kept |
|---|---|---|---|
| **Plugins** | the hub's plugin supervisor stops every plugin process (`SIGTERM`, then `SIGKILL` as today) and starts none; install, update and removal through the store are refused (`feature_off`) | the Plugins items of Services and of the store bar, the plugin tabs and pages in the node window | the plugin folders, their data, their approved permissions, the store's index cache |
| **Apps** | the hub's **management** of apps stops: no install, no store entries, no reconciling, no app API (`feature_off`). **The containers that run keep running**: they are workloads on the nodes, not the hub's runtime, and a switch must not stop somebody's service (ECO-5, UPD-8). *This is the reading of the maintainer's words that this page chooses; the maintainer is asked to confirm it in the pull request.* | the Apps launcher, the Apps items of Services and of the store bar | every installed app, its definition and its data |
| **Automations** | nothing runs yet (the designer keeps drafts, #476); when a scheduler exists it stops | the Automations item of the dock | the saved automations |

**Turning a feature back on** starts the runtime again: the supervisor starts the plugins that were installed; the app management reads the definitions again. Nothing is reinstalled.

**Plugins that add a dock item.** None does: #560 is answered, **no plugin item in the dock**; a plugin's fleet-wide page is reached from Services ([0719](../../ecosystem/plugins/0719-fleet-wide-plugin-pages-inside-services.md)). So with Plugins off those pages are not reachable, the plugin tabs of the node window disappear, and nothing is left on the dock to hide.

## 4. The dashboard

- **Settings** has one switch per feature in the existing category, drawn with the components that exist (`dashboard/src/components/`; UX-4), in English and Italian (UX-1). Each says what it does and what stays when it is off. A switch locked by the file says so. A person without `core.configure` sees the state read-only, and without `settings.view` does not see the category at all (UX-3, SEC-10).
- **The dock and the bars hide a feature that is off, for everyone** (maintainer). **Reading of UX-3 chosen here:** an administrator "always sees every feature, with how to enable it" is met **in Settings**, where each switch is shown with what it does and, when off, "turned off; turn it on here"; the dock itself does not show a feature that is off. If the maintainer wants the dock to show it locked for administrators, it is one line of the dashboard and no change of the API.
- A person who opens the address of a hidden page (a bookmark) is sent to the dashboard with a notice that says it is turned off.
- **The browser keys go.** `regulus.feature.plugins`, `regulus.feature.apps` and `regulus.feature.automations` are no longer read once the hub answers `GET /api/settings/features` (the hub is the only source, ARCH-7) and are removed from the page's storage. Automations drafts, which are kept in the browser for another reason (#476), are not touched.

## 5. What is not decided here

- What the **Apps** switch does to running containers is the reading above, to be confirmed.
- The wording of the texts is for the implementation, with both languages.
- A switch per **node** or per account is not wanted (the verdict says one for the group).

## Implementation issues (milestone M6)

[#1138](https://github.com/Stellatinus/Regulus/issues/1138) storage, `GET`/`PUT /api/settings/features`, `core.configure`, step-up, audit, the file override and the one-time default of an existing installation; [#1139](https://github.com/Stellatinus/Regulus/issues/1139) the runtime gates (plugin supervisor and store, app management, the `feature_off` answer, `busy`); [#1140](https://github.com/Stellatinus/Regulus/issues/1140) the dashboard: Settings switches, the dock and bars, the removal of the browser keys; [#1141](https://github.com/Stellatinus/Regulus/issues/1141) `[Test]` on a real hub with a running plugin and an installed app.

Everything above is design. Nothing was run (ENG-1).
