# Plugins

A plugin adds features to Regulus: on the servers (agent side), on the hub, and in the dashboard. It is a **separate program**, released on its own, that Regulus starts and talks to over gRPC on a local Unix socket. A plugin that crashes or hangs ends its own process, never the agent's or the hub's.

A plugin is **code that extends Regulus**. It is not how third-party software such as Plex or Radarr is installed (those are **apps**, which run in containers and need no plugin), and it is not the same as a **manager** (a function of a server such as the firewall or RAID, which a plugin may implement). See [Managers, backends and apps](../managers-and-apps.md). The words *extension* and *add-on* are not used.

This folder is the guide to the plugin system. Read the pages in order:

| Page | What it covers | Status |
|---|---|---|
| [Manifest](manifest.md) | `plugin.yaml`: id, version, plugin API, the Regulus versions it needs, components, permissions | implemented (#19) |
| [Runtime](runtime.md) | how Regulus finds, starts, checks, restarts and stops plugins; the contract on the socket; limits and security; where their state is shown | implemented on the agent (#19) and the hub (#262) |
| [Writing a plugin](writing-a-plugin.md) | the example plugin, making your own step by step, the SDK for Go, other languages, packaging | implemented (#19, regulus-plugins#2) |
| [The plugin store](store.md) | what lives in which repository, channels and versions, the development repository, the index, requirements between plugins, updates, kinds and audiences, other sources | **design**; the read side, **install, update and remove** (hub only, root helper) are built, **not verified** on a real hub; rollback, pinning, requirements and automatic mode are not (regulus-plugins#1, regulus-plugins#3) |

**Where the issues are.** The plugins themselves and the catalog live in their own repository, [Stellatinus/regulus-plugins](https://github.com/Stellatinus/regulus-plugins); the **store client** (the dashboard page, the index reader, installation) lives here, with the code ([the plugin store](store.md)). The issues about the store moved there on 2026-11-25: the lifecycle, index and installation (formerly #20) is `regulus-plugins#1`, the example plugin and guide (formerly #22) `regulus-plugins#2`, third-party plugins (formerly #23) `regulus-plugins#3`, and the plugin for free-tier cloud servers (formerly #163) `regulus-plugins#4`. The runtime, the contract, the SDK, the host side of plugins (#261), the isolation (#267), the dashboard widgets (#21) and the tests of the runtime stay here, with the code. A reference written `regulus-plugins#N` is an issue of the other repository.

The code is in `internal/plugin` (manifest, discovery, supervisor), `sdk/` (the public Go module for plugins, with the generated contract), `proto/regulus/plugin/v1` (the contract's source) and `plugins/example-hello` (the example).

> **Hub-only (#496, #566).** Plugins run on **hubs only**, and the redundant hub has the same plugins ([#496](https://github.com/Stellatinus/Regulus/issues/496), [Direction of 2026-11-26](../ui-and-apps-direction.md), `ECO-2`). The agent plugin runtime was removed (#566).

## What exists and what does not

| Part | Issue | Status |
|---|---|---|
| Manifest format, validation, version ranges | #19 | **implemented**, unit tests |
| Discovery of the plugins directory | #19 | **implemented**, unit tests |
| Runtime: separate processes, gRPC on a Unix socket, identity check, health checks, restart with backoff, giving up, stopping the process group | #19 | **implemented** for the hub (`plugins_dir`; plugins are on the hubs only, #496, #566: the agent-side runtime was removed), tests with real processes; **not verified** on a real server (no `[Test]` run yet) |
| Running plugins on the hub | #262 | **implemented** (`plugins_dir` of the hub), tests with real processes; **not verified** on an installed hub |
| State of the plugins outside the log | #262 | **implemented**: `GET /api/plugins` (hub; the `agents` list it still returns is not shown by the dashboard since #535 and goes with the agent component, see #496), the console's Status tab and `regulus status` (hub); agents report theirs with their metrics; and the dashboard's **Plugins** page (`dashboard/src/PluginsPage.tsx`), which reads `GET /api/plugins` again when the hub pushes `plugins.changed`. The page was opened on a real hub with no plugin directory on 2026-11-24 and said so; it has **not been checked** with a running plugin on an installed hub (#310, #327) |
| The host side of plugin features (what a plugin can ask Regulus for, how its data reaches the dashboard) | #19 follow-up | **not designed**: today a plugin can only prove it runs and is healthy |
| Index, signatures, installation, update and removal (hub only, root helper `regulus plugin-apply`) | regulus-plugins#1 | **implemented** (2026-11-26; rollback, pin and requirements between plugins 2026-12-15), tests with a fake signed index and the helper in-process; **not verified** as root under systemd or against a real release. Not built: the automatic mode, per-plugin update mode |
| Dashboard widgets loaded at runtime | #21 | **minimal version implemented**: a plugin's module is served by the hub and shown in a sandboxed frame as a **tab of the node window** (`components.ui.node_tab`); other places for widgets (the Dashboard grid) are not built. Not verified on an installed hub: the frame mechanics were checked in headless Chromium against a stand-in server (see [Runtime](runtime.md#the-page-of-a-plugin-in-the-dashboard-21-261)) |
| What a plugin's page can read from the hub | #261 | **minimal read door implemented**: `POST /api/plugins/{id}/call` with a fixed list of two read-only operations (`inventory.disks`, `inventory.disk_moves`), built for Disks. **This is not the host API of #261**: a plugin program still cannot call the hub, store data or draw its own widgets, and the list grows by a change of the core |
| Example plugin and developer guide | regulus-plugins#2 | **done as far as the system goes**: the example (agent and hub component, state in its data directory, health, a provisional widget), a step-by-step guide and a packaging script. A *real* plugin that does something for the dashboard needs the host side (open question 1) and the widget loader (#21) |
| Third-party plugins | regulus-plugins#3 | after the internal system is stable |
| Skills for the AI assistant | #68 | `skills` is not accepted in the manifest yet |

The platform has a **test plugin that breaks on purpose**, never in the store: [the test plugin](test-plugin.md).

## Core and plugins are versioned separately

The **core** (hub, agent, dashboard) has one version number and one release (`vX.Y.Z`). Each **plugin** has its own version and is released on its own, with tags of the form `plugin/<id>/vX.Y.Z` *(proposed)*. A plugin can therefore be updated without updating the core, and the other way round. The release listing of the core already ignores those tags and reads further pages when plugin releases fill the first one (#213).

Two numbers tie them together, both checked when a plugin starts:

- **`api`**: the plugin API version the plugin speaks, the contract in `proto/regulus/plugin/v1` and the meaning of `plugin.yaml`. Regulus runs plugins whose `api` is between `plugin.MinAPIVersion` and `plugin.APIVersion` (both 1 today). See [Versioning](../versioning.md).
- **`requires`**: the range of Regulus releases the plugin works with, for example `">=0.3.0 <0.5.0"`.

## Index, installation and updates (regulus-plugins#1, design)

The full design is [the plugin store](store.md); this is the short version.

- CI publishes an `index.json` listing each plugin, its versions, **checksums** and **compatibility** (`api`, `requires`). The format has a `source` field so other sources can be added later (regulus-plugins#3).
- The hub installs, updates and removes plugins from the dashboard, shows the requested permissions before installing, verifies signatures and distributes the plugin to the agents that need it, over the agents' existing connection, like the core's updates.
- The same three update modes as the core (`manual`, `download`, `automatic`), with a per-plugin override.
- A plugin's version can be **pinned**, and the previous version is kept for a **rollback**.
- *Proposed* layout on disk once versions are kept side by side: `<plugins dir>/<id>/<version>/` with `<id>/current` naming the one that runs. Today a plugin is `<plugins dir>/<id>/` (see [Runtime](runtime.md)); the change is for regulus-plugins#1 to make.

## Dashboard widgets (#21)

**What is built (2026-11-26):** one place for a plugin's UI, a **tab of the node window** (`components.ui.node_tab`), and the read door of the next section. The rest of this section is the design it follows; where the build differs it says so ("Built differently").

Plugins ship widgets as JavaScript modules (`components.ui.module` in the manifest), served by the hub and registered at runtime. A broken widget only breaks its own frame (the dashboard already isolates widgets, see [Dashboard](../dashboard.md)): that is an error boundary, which keeps a crash local, **not a security boundary**.

### How widget code is isolated from the session (#315)

A module served from the hub's own origin passes the Content-Security-Policy and would run with the viewer's cookie, so it could call every API the viewer can (create users, reset two-factor, start updates). The manifest's `permissions` cannot be enforced on code that has that power. So, before any widget loader exists:

- **A widget never runs in the dashboard's page.** It runs in an `<iframe sandbox="allow-scripts">` **without** `allow-same-origin`, which gives it an opaque origin: no cookie, no `localStorage`, no access to the parent's DOM, and `fetch` to the hub arrives without the session. The module is served with its own response header `Content-Security-Policy: sandbox allow-scripts; default-src 'none'; script-src 'self'` so that opening its URL directly gives it the same empty origin, and with `connect-src 'none'`: the frame cannot call out. *(Built: `GET /api/plugins/{id}/module` sends this header; the page for the frame is the inlined one, below.)*
- **The only door is `postMessage`.** The dashboard answers a small set of messages from the frame (read the metric series the widget declared, read its own plugin's data, show a notification) and forwards each one as an ordinary API call **made by the dashboard for the plugin id**, which the hub checks against the permissions of the manifest the administrator approved, and against the viewer's own permissions as well (the narrower of the two wins). Nothing in this API writes, until a later design adds write operations with their own approval (#261).
- **No exception for first-party plugins.** A signed first-party plugin would be easier to run in the page, but that makes the rule depend on a list and a signature that regulus-plugins#3 has not designed; one mechanism for every plugin keeps the example plugin (regulus-plugins#2) honest.
- **Cost:** a widget cannot share a stylesheet or a React tree with the dashboard. It gets the theme as a few CSS variables sent in the first message and a size from the frame. #21 decides the message format; this section decides that it is not the page.

**Built differently from the paragraph above.** The module is **not** fetched by the frame (an opaque origin sends no cookie, so it could not authenticate). The hub serves **one HTML page with the module inlined** (`GET /api/plugins/{id}/ui`), with its own policy that allows the two inline scripts by hash and no network, and the dashboard puts that page in the frame; so a module is one self-contained file. The dashboard's own policy does not apply to that page (a frame loaded from a URL has its own), and the page can be framed only by the hub's own origin. Only the dashboard, as the logged-in person, calls the hub, through `POST /api/plugins/{id}/call`.

[Decisions](../decisions.md) records the choice. #21 and #261 must follow it.

## Pages of a plugin that are not a tab of a node (#719, agreed 2026-12-14, not built)

Several planned plugins are about the whole fleet (Uptime Monitor, Fleet Reports, Energy and Cost, Advanced Metrics, Network Exposure). The maintainer decided where they show:

- **A new component, `components.ui.page`**: a plugin declares a page with an id, a title in English and Italian and an icon from a fixed set. It runs in the **same sandboxed frame** as the tab (no cookie, no network, `postMessage` only), with a context that has **no node**.
- **It is reached from Services**, in a list of plugin pages, at its own route. A person sees an entry only if the plugin is running and the permissions of the plugin and of the viewer allow at least one of its operations; an administrator sees every page and the reason one cannot be used.
- **What it reads** is the closed list of the core, grown by [#520](https://github.com/Stellatinus/Regulus/issues/520); the first reads that are not tied to a node are [the stored metrics series](runtime.md#reads-of-the-metrics-history-720-agreed-not-built) (#720).
- **#560 is answered: no plugin item in the dock.** The dock keeps its sections; the *Show in the dock* switch, the limit of two items and the rest of the earlier proposal are **not built** and not planned. The decision of design v3 (plugins live inside Services) stands.

The decision, with what is rejected and the implementation issues, is [fleet-wide plugin pages](../decisions/ecosystem/plugins/0719-fleet-wide-plugin-pages-inside-services.md). Nothing here is built: today a plugin can add only `components.ui.node_tab`.

## Repository layout (regulus-plugins#2)

`plugins/example-hello` stays in this repository: the tests of the runtime build and run it. The plugins that are released through the store live in [regulus-plugins](https://github.com/Stellatinus/Regulus-Plugins), in `plugins/<id>/`, with the manifest and the source next to each other ([the plugin store](store.md) says how that repository is laid out).

## Third-party plugins (regulus-plugins#3)

Later, after the internal plugin system is stable: extra index sources, an **allowlist of trusted signers**, warnings for unsigned plugins and sandboxed permissions. The design is in [the plugin store](store.md), "Other sources and trust"; until isolation exists, formats are kept ready and nothing more.

## Footprint and small hubs (#603)

- **Measured cost** (2026-11-30, `linux/amd64`): `plugins/example-hello` has a **10.8 MB** binary and **11.1 MB RSS** resident memory beside a **36.7 MB** hub (~11 MB of RAM per plugin with a program).
- **UI-only plugins cost 0 MB of hub RAM:** a plugin with only `components.ui` (no program) spawns no OS process; its cost is a file on disk and bytes in the browser.
- **What was not measured:** `arm64`, and a plugin doing real work (the example does none). The figures above are one plugin on one machine, not a limit.
- **Per-plugin RAM in the product:** `GET /api/plugins` (`memory_bytes`) and the **Plugins** page show the resident memory (`VmRSS`) of each running plugin's process when the list is read; the supervisor finds the process from its socket (`internal/plugin/memory_linux.go`). Only that process is counted, not what it may have started. Absent is *not known*, never 0; a UI-only plugin has no process. The page reads the list again when a plugin changes, not on a timer, so the value is the one of that moment.
- **Warning on a `small` hub (decided, not built):** a plugin with a program is not to be blocked there, only warned about. Regulus has **no marking of a hub as small** today (`pure-hub` means something else), so there is nothing to hang the warning on and none is shown.
- **No shared plugin process (`ECO-2`):** plugins stay separate isolated processes rather than sharing one supervisor process, so isolation is preserved ([decision](../decisions/ecosystem/plugins/0603-plugin-ram-cost-and-small-hubs.md)).

## Open questions

1. **What a plugin can do.** The contract has only `Describe` and `Health`. What a plugin offers (metrics for the dashboard, commands an administrator runs, data the hub stores) and what it may ask of the host (a key-value store, the hub's audit log, the agent's connection) is the next design step. It must say how the permissions of the manifest are enforced.
2. **Dependencies between plugins.** Proposed in [the plugin store](store.md), "Requirements": plugins provide and need *capabilities* (`mail.send@1`), and removing or updating a provider that others need is **blocked**, with the dependents named. The manifest keys `provides` and `needs` are accepted and validated ([Capabilities](capabilities.md), #464), and since #518 the store and the supervisor enforce them (install, update, remove, rollback and start).
3. **Tag format.** Is `plugin/<id>/vX.Y.Z` confirmed, and does the release workflow publish plugins from those tags?
4. **Plugin signatures.** Do internal plugins use the same Sigstore keyless signature as core releases?
5. **Isolation.** Answered, not built: a user per plugin, a systemd template unit with strict sandboxing, folder grants approved by an administrator, only what the Host API mediates is logged, and an install record for clean removal; Linux only ([decision #267](../decisions/ecosystem/plugins/0267-plugin-isolation-without-containers.md)). Today a plugin still runs as the hub's user (see [Runtime](runtime.md), "Security").
6. **Skill parameters.** JSON Schema is the candidate (#68); also undecided: several risk levels per skill, and how the assistant discovers a server's skills.
