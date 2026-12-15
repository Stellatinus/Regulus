# Plugin runtime

How Regulus runs plugins (`internal/plugin/supervisor.go`). The supervisor is implemented and tested with real processes. It is started by the **agent** and by the **hub** when their `plugins_dir` is set; each starts the component of its own role.

## Turning it on

Plugins are off by default. Name a plugins directory in the configuration:

| Where | Setting | Flag | Variable | Default |
|---|---|---|---|---|
| agent | `plugins_dir` in `agent.yaml` | `--plugins-dir` | `REGULUS_AGENT_PLUGINS_DIR` | empty: no plugin runs |
| hub | `plugins_dir` in `config.yaml` (also `regulus config set plugins_dir ...`) | `--plugins-dir` | `REGULUS_PLUGINS_DIR` | empty: no plugin runs |

Restart the agent or the hub after changing it. The plugins directory is read once, at start: adding or removing a plugin needs a restart until the dashboard can install plugins (regulus-plugins#1). A plugins directory that does not exist means no plugins; one that cannot be read is logged and shown as a problem in `GET /api/plugins`.

The hub runs its plugins beside its servers (`Hub.Serve`, `internal/hub/plugins.go`): the sockets are in `<data_dir>/plugins-run`, the plugins' data in `<data_dir>/plugins-data/<id>`. A plugin with only an `agent` component is not started on the hub, and the other way round. The hub's built-in agent runs no plugins.

## The plugins directory

```
<plugins_dir>/
  example-hello/          one directory per plugin, named after its id
    plugin.yaml
    bin/example-hello
  docker/
    plugin.yaml
    bin/docker-agent
```

The store (docs/plugins/store.md) installs plugins in a second layout, which discovery follows as well:

```
<plugins_dir>/
  disks/
    0.1.0/                the unpacked package: plugin.yaml, programs, ui module
    0.2.0/
    current -> 0.2.0      a relative link naming the version that runs
    source.json           which source it came from, and the previous version
```

`current` must be a link to one directory next to it (no absolute path, no `/`, no `..`, no leading dot); anything else makes the plugin `invalid`. A plugin with no `current` is the flat layout above. The supervisor reads the directory **once, when it starts**: after the store installs, updates or removes a plugin the hub starts it again (`Hub.ReloadPlugins`), which restarts every plugin of the hub. A plugin with only a `ui` component has no program and is never started, so it is not in the supervisor's status; the store lists what is on disk.

- A directory whose `plugin.yaml` is missing or invalid, or whose name is not the plugin's `id`, is logged as a problem, never started, and listed with the state **`invalid`**: its directory name as id, no version, and the reason as its last error. Its manifest cannot say which role it is for, so every host reading the directory lists it.
- Hidden entries (starting with `.`) and plain files are ignored.
- A **symbolic link** in place of a plugin directory is refused (and listed as `invalid`): a plugin must be a real directory.
- Only plugins with a component for the role are started: an agent starts `components.agent`.
- A plugin whose `api` or `requires` does not match this Regulus is **incompatible**: logged and never started.

## The life of a plugin

```mermaid
stateDiagram-v2
    [*] --> starting
    starting --> running: socket opened, Describe matches the manifest
    starting --> restarting: exits, no socket in 10 s, wrong identity
    running --> restarting: exits, or 3 health checks in a row fail
    restarting --> starting: after a pause (1 s, doubling, up to 1 min)
    restarting --> failed: more than 5 stops within 10 min
    running --> stopped: the agent stops
    failed --> [*]
    stopped --> [*]
```

1. **Start.** The component's `command` is resolved (links followed, must stay inside the plugin directory, must be an executable regular file) and started with `args`, in the plugin directory, in **its own process group**, with a clean environment:

   | Variable | Value |
   |---|---|
   | `REGULUS_PLUGIN_SOCKET` | the Unix socket the plugin must listen on |
   | `REGULUS_PLUGIN_ID` | the plugin id |
   | `REGULUS_PLUGIN_ROLE` | `agent` or `hub` |
   | `REGULUS_CORE_VERSION` | the version of Regulus |
   | `REGULUS_PLUGIN_DATA_DIR` | a directory of its own, mode 0700: `<data_dir>/plugins-data/<id>` of the agent or the hub |
   | `PATH` | `/usr/local/bin:/usr/bin:/bin` |

   Nothing else from the host's environment is passed, so no setting or secret leaks into a plugin: on the hub, the environment holds the database password (`REGULUS_DATABASE_PASSWORD`). Tested: `TestAPluginGetsACleanEnvironment` (`internal/plugin`) and `TestTheHubRunsItsPlugins` (`internal/hub`), with the password set in the host's environment.
2. **Identity.** The plugin has 10 seconds to open its socket. Regulus then calls `Describe`, and the answer must give the **same `id`, `version` and `api` as the manifest**. A program that says it is something else is stopped. This catches a wrong binary in the right directory.
3. **Health.** Every 15 seconds Regulus calls `Health` (5 s timeout). **Three failures in a row** restart the plugin: no answer, an error, or `NOT_SERVING`. The plugin's message is kept as the reason.
4. **Restart.** A plugin that exits, or fails its checks, is started again after a pause. The pause starts at 1 second, doubles each time up to 1 minute (with a random spread), and starts over after the plugin ran for a minute.
5. **Giving up.** More than **5 stops within 10 minutes** make the plugin `failed`. It is not started again until the agent (or hub) restarts, and its last error is kept.
6. **Stop.** When the agent or the hub stops, every plugin's process group gets `SIGTERM`. Whatever is still running 10 seconds later gets `SIGKILL`. Children a plugin started are stopped with it, and also when the plugin exits by itself. The socket is removed.

What a plugin prints goes to the host's log (agent or hub), one entry per line, with the plugin id and `stream=stdout|stderr`. Lines are cut at 1000 bytes and at most 50 lines a second are kept, so a noisy plugin cannot flood the log.

### States

`starting`, `running`, `restarting`, `failed`, `incompatible`, `stopped`, `loaded` (a plugin that is only a page in the dashboard, with no process to run for this role, such as Disks: it is installed and served, and listed so; before 0.4.1-beta.3 it was missing from the list), `unmet` (a non-optional capability it needs is not provided by an installed plugin, #518) and `invalid` for a directory that is not a usable plugin, with the number of restarts, the last error, when the plugin entered the state and the process id (`Supervisor.Status`).

Where they are shown:

- **`GET /api/plugins`** (permission `servers.read`): the hub's plugins and, for each connected agent with a plugins directory, the plugins it reported with its last metrics (every metrics interval, 10 s by default). See [HTTP API](../http-api.md) and `internal/hub/openapi.yaml`.
- **`/api/stream`**: a `plugins.changed` event (`source` `hub`, or `agent` with its `id`) when a plugin of the hub changes state, restart count or last error, or when an agent's report differs from its last one. It carries no state; the client reads `GET /api/plugins` again.
- **The console** (Status tab) and **`regulus status`** (text, `--plain` as `plugin.<id>=<state> <version> restarts=<n>`, `--json`): the hub's plugins, when the hub has a plugins directory. The **Health** tab has a `plugins` check that warns when one is `failed`, `incompatible` or `invalid`, or when the directory cannot be read.
- **The agent protocol** (#566, #662): `MetricsReport.plugins` and `plugins_enabled` were **removed**: an agent runs no plugin and reports none, and the hub ignores what an older agent still sends. The numbers 7 and 8 and the names `plugins` and `plugins_enabled` are **reserved** in `agent.proto` and the message `PluginStatus` is gone, so nothing can reuse them by mistake. An agent of a previous release that still sends them is read as unknown fields, which is what add-only means ([Versioning](../versioning.md), "The agent protocol").
- **The dashboard's Plugins page** ([Dashboard](../dashboard.md)): the same as the API, read again when the live stream says something changed.

## Why a crash cannot take the agent down

- A plugin is **another process**. No plugin code is loaded into the agent: no Go `plugin` package, no shared library.
- The only link is a gRPC client on a Unix socket. Every call has a timeout, and an error is counted, never propagated.
- The supervisor runs **beside** the agent's connection to the hub, not inside it (`cmd/regulus/agent.go`, `startPlugins`). `agent.Run` never waits for a plugin; it only reads the supervisor's status for its reports.
- On the hub it runs beside the HTTP and agent servers (`internal/hub/plugins.go`); the API only reads its status.
- Nothing a plugin does makes the supervisor return an error. Only an unreadable plugins directory does, and then the agent logs it and runs without plugins.

Tested in `internal/plugin/supervisor_test.go`: a plugin that keeps crashing ends `failed` while another keeps running with the same process id. On the hub, `TestTheHubRunsItsPlugins` (`internal/hub/plugins_test.go`) runs the example plugin built from source beside one that crashes at every start: the crashing one ends `failed`, the example keeps running as the same process, the hub keeps answering, and `GET /api/plugins` shows both. Also tested: an impostor, an unhealthy plugin, one that never opens its socket and ignores `SIGTERM`, a child process outliving its plugin, a command that leads outside its directory, and the example plugin built from source.

## The contract on the socket

`proto/regulus/plugin/v1/plugin.proto`, served **by the plugin**:

| RPC | When | The plugin answers |
|---|---|---|
| `Describe(host_api_version, host_version, role)` | once per start | its `id`, `version`, `api_version` |
| `Health()` | every 15 s | `SERVING`, or `NOT_SERVING` with a message for the administrator |

This is the whole contract today. What a plugin can offer and ask for is the next design step ([Plugins](README.md), open question 1). The contract follows the rules of [Versioning](../versioning.md): fields are only added, and a change of meaning raises the plugin API version.

## Security

What is protected today:

- the agent's process and memory (separate process);
- the agent's environment and settings (clean environment);
- the files of other plugins and the agent's data, against mistakes: each plugin has its own data directory, mode 0700. This is **not** a protection against a malicious plugin, which runs as the same user;
- the system against a forgotten process: process groups are stopped;
- a wrong program: identity check, and the command must stay inside the plugin directory.

What is **not** protected yet, and must be before plugins come from anywhere but this repository (regulus-plugins#1, regulus-plugins#3):

- **Same user, same sandbox.** A plugin runs as the agent's user (`regulus`) under the agent's systemd hardening. It can read what the agent can read, including the agent's key in its data directory. On the hub it runs as the hub's user and can read what the hub can read: the database file (SQLite), `secret.key`, the CA key and `/etc/regulus/regulus.env` with the database password. The clean environment keeps the password out of the plugin's variables, **not** out of its reach: a hub plugin must be trusted as much as the hub. **Designed, not built:** a user per plugin, a systemd template unit with strict sandboxing, folder grants the administrator approves, and an install record for clean removal ([decision #267](../decisions/ecosystem/plugins/0267-plugin-isolation-without-containers.md), implementation issues in M6). Until it is built, treat a plugin as trusted as the hub.
- **No signature check.** Whatever is in the plugins directory runs. Who can write that directory controls what runs, so keep it owned by root and not writable by `regulus`.
- **Permissions are not enforced.** The manifest's `permissions` are a request with no effect yet.
- **No resource limits** per plugin beyond the agent's own (memory, CPU, number of processes).

The restart rules bound how often a broken plugin costs a start: at most 6 starts in 10 minutes, then nothing.

## Not verified

The runtime has run in tests with real processes, sockets and signals, on Linux. It has **not** run on an installed agent or hub under its systemd unit. The unit's hardening (`MemoryDenyWriteExecute`, `SystemCallFilter`, `ProtectSystem`) applies to plugins as well, and some plugins may need it relaxed. A `[Test]` issue should cover this before the first real plugin (regulus-plugins#2).

## The page of a plugin in the dashboard (#21, #261)

A plugin with `components.ui` has a page in the dashboard. Today the only place for it is a **tab of the node window** (`components.ui.node_tab`, [Manifest](manifest.md)); the tab is placed after General and the node window shows it for the node it was opened on. It needs `plugins_dir` on the hub; the files are read from `<plugins dir>/<id>/current/` when that exists (versions side by side) and from `<plugins dir>/<id>/` otherwise.

| Route | Who | What |
|---|---|---|
| `GET /api/plugins/ui` | any logged-in user | the plugins with a page and their tabs |
| `GET /api/plugins/{id}/ui` | any logged-in user | the page for the frame: the module inlined, with its own policy |
| `GET /api/plugins/{id}/module` | any logged-in user | the module file, as it is |
| `POST /api/plugins/{id}/call` | a person with the core permission behind the operation | the bridge, below |

**The frame.** `<iframe sandbox="allow-scripts">` **without** `allow-same-origin`: an opaque origin, so no cookie, no `localStorage`, no access to the dashboard, no way to call the hub. The page's policy is `sandbox allow-scripts; default-src 'none'; script-src 'sha256-…' 'sha256-…'; style-src 'unsafe-inline'; img-src data:; connect-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'`: the two scripts of the page (a short one of the hub's that applies the theme, and the module) by hash, nothing else. The hub refuses to serve a module that contains `</script` or `<!--`. The module is **one file** with no imports.

**The messages (protocol 1, `dashboard/src/pluginFrame.ts`).** The dashboard accepts a message only when `event.source` is that frame's window, and replies with `postMessage(…, "*")` (an opaque origin cannot be named) to that window only.

| Direction | Message |
|---|---|
| page → dashboard | `{regulus:1, type:"ready"}` once its listener is on; `{regulus:1, type:"request", id, op, params}`; `{regulus:1, type:"resize", height}` (kept between 120 and 4000 px) |
| dashboard → page | `{regulus:1, type:"init", locale:"en"|"it", theme:{"--var":"value"}, context:{node}}` after `ready`; `{regulus:1, type:"response", id, ok:true, data}` or `{…, ok:false, error:{code, message}}`; `{regulus:1, type:"theme", theme}` when the theme changes |

The theme is the dashboard's CSS variables (`--bg`, `--surface`, `--ink`, `--muted`, `--line`, `--ok`, `--warn`, `--crit`, `--chart-disk`, `--shadow-card`, `--f-body`, `--f-mono` and a few more; the list is `THEME_VARS` in `dashboard/src/pluginFrame.ts`); the page applies only names that start with `--`. A tab has **no title drawn by the core**: the tab already carries the plugin's name, and the whole space under it belongs to the page, which draws its own section titles (#688). A page that does not say `ready` in 10 seconds is shown as failed, with a button to try again.

**The bridge.** `POST /api/plugins/{id}/call` `{op, params}`. The operations are a **fixed list in the core** (`internal/plugin/bridge.go`); a plugin cannot add one, and every one is read-only. Today: `inventory.disks` `{node}` and `inventory.disk_moves` `{limit?}`, which answer exactly like `GET /api/agents/{id}/disks` and `GET /api/disks/moves`. An operation is run only when **all** hold (the narrower wins): the plugin is installed and has a page; the plugin's manifest **requests** the permission the operation needs (`<id>.read`); the logged-in person has the **core** permission behind it (`inventory.read`). Errors carry a stable `code` (`plugin_not_found`, `plugin_op_unknown`, `plugin_permission_not_requested`, `plugin_forbidden`, `plugin_bad_params`, `plugin_op_unavailable`) that the frame gets in `error.code`.

**What this does not do.** A plugin's permissions are what it asks for: an administrator does not approve them when installing yet (#61), so "the plugin requests it" is the only plugin-side check. There is no way for a plugin program (agent or hub component) to call the hub; this is the door of the page only. The frame can still draw anything and can ask the dashboard for the allowed operations as often as it likes (no rate limit). The core's own panel of the same data is hidden when the Disks plugin's tab is installed.

**Checked and not checked.** The Go routes and the dashboard code are tested. The frame, the policy by hash, the message round trip, and what the page cannot do (read a cookie, use storage, touch the dashboard's DOM, call `fetch`) were run in headless Chromium against a stand-in server that sends the real page, with the dashboard's own headers on the parent (2026-11-26). They have **not** been run in a browser against a real hub with a real installed plugin.

### Reads of the metrics history (#720, agreed, not built)

The next reads of the bridge are `metrics.series` `{node, metric, from, to, step?}` and `metrics.summary` `{node, metric, from, to}`, built as **the first case of the general rule of #520**, not as two more fixed entries. They answer from the same code as `GET /api/agents/{id}/metrics`, from the stored buckets, which hold **one averaged value per bucket**: a minimum, a maximum or a percentile is therefore **of the bucket averages** and the answer says `basis: "bucket_average"`, its tier and its step. Three protections are mandatory: a **maximum number of points** (the answer is downsampled and says so), a **maximum window** (never beyond the retention) and a **rate limit per plugin**; the proposed values (500 points, at most 90 days, 30 calls a minute) are settings with a ceiling and have not been measured. The call needs the plugin's own `<id>.metrics.read`, approved by an administrator, and the viewer's `servers.read` and node visibility; the narrower wins. See [the decision](../decisions/ecosystem/plugins/0720-plugin-reads-of-the-metrics-history.md).
