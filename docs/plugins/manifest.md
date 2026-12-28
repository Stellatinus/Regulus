# Plugin manifest (`plugin.yaml`)

Every plugin has a `plugin.yaml` at the top of its directory. Regulus reads it strictly (`internal/plugin/manifest.go`): an unknown key is an error, so a misspelt key is never silently ignored.

```yaml
id: docker
version: 0.3.1
name: Docker
description: Containers of each server.
api: 1
requires: ">=0.3.0 <0.5.0"
components:
  hub:
    command: bin/docker-hub
    args: [--quiet]
  ui:
    module: ui/widgets.js
permissions:
  - id: docker.containers.read
    description: See the containers.
  - id: docker.containers.restart
    description: Restart a container.
```

## Keys

| Key | Required | Meaning and rules |
|---|---|---|
| `id` | yes | Names the plugin everywhere: its directory, its permissions, its release tags. 2 to 40 characters: lower-case letters, digits and single hyphens, starting with a letter (`docker`, `smart-disks`). It never changes. |
| `version` | yes | The plugin's own version, SemVer, without a leading `v` (`0.3.1`, `1.0.0-beta.2`). |
| `name` | yes | Shown to the administrator. |
| `description` | no | Shown to the administrator. |
| `api` | yes | The plugin API version the plugin speaks. Regulus runs it only if it speaks that version (today: `1`). |
| `requires` | no | The Regulus releases the plugin works with: constraints separated by spaces or commas, all of which must hold. Operators `>=`, `>`, `<=`, `<`, `=`. Empty means any. A development build of Regulus (not a release) runs any plugin whose `api` it speaks. |
| `components` | yes, at least one | The parts of the plugin, below. |
| `permissions` | no | What the plugin asks to be allowed, below. |
| `kind` | no | What the plugin is for: `manager`, `integration` or `feature`. A hint for the Store page, not for the runtime. |
| `audience` | no | Who it is meant for: `admin` (the default) or `everyone`. A hint for the dashboard, **never a security boundary**. |
| `provides` | no | The capabilities this plugin offers, each as `name@major` (`mail.send@1`). |
| `needs` | no | The capabilities of other plugins this one uses: `capability` and `optional`, below. |

### Version ranges

Versions are compared as SemVer, with **one exception**: `<X.Y.Z` also leaves out the pre-releases of `X.Y.Z`. In plain SemVer `0.5.0-alpha.1` comes before `0.5.0`, so `<0.5.0` would let the first alpha of 0.5 run a plugin that says it does not work with 0.5. A plugin author who writes `<0.5.0` means "not the 0.5.0 release line", so that is what it means here.

| `requires` | 0.2.9 | 0.3.0 | 0.4.7 | 0.5.0-alpha.1 | 0.5.0 |
|---|---|---|---|---|---|
| `>=0.3.0 <0.5.0` | no | yes | yes | no | no |
| `>=0.3.0` | no | yes | yes | yes | yes |
| `=0.3.0` | no | yes | no | no | no |

### Components

| Component | Keys | What it is |
|---|---|---|
| `hub` | `command`, `args` | A program started on the hub. Plugins run on hubs only (ECO-2). |
| `agent` | `command`, `args` | **Not supported.** Nothing starts it. A new manifest that declares it is refused; one already installed keeps loading and the component is ignored with a warning. See "The agent component" below. |
| `ui` | `module`, `node_tab` | A JavaScript module for the dashboard (#21). It is served to the dashboard and run in a sandboxed frame ([Runtime](runtime.md#the-page-of-a-plugin-in-the-dashboard-21-261)). Must end in `.js`, be **one self-contained file** (no `import` of other files: the frame has no session to fetch them with) and not contain `</script` or `<!--`. At most 2 MiB. |

`node_tab` (optional) adds a tab to the node window that shows the module for the node:

```yaml
components:
  ui:
    module: ui/disks.js
    node_tab:
      id: disks          # lower-case letters, digits, single hyphens, 2 to 40
      title:
        en: Disks        # required, at most 24 characters
        it: Dischi       # optional; English is shown when it is missing
      permission: inventory.read   # optional; see below
```

`permission` is the permission of the **core** a person must hold to see the tab (#629): a person without it does not see the tab at all, instead of a tab that says "not allowed". It is only what the dashboard shows; the hub keeps refusing the page's calls. When it is missing, the hub uses the one core permission that the bridge operations the plugin requests all need (`disks.read` needs `inventory.read`), and the tab shows to everyone when there is none.

A plugin has at most one tab. The tab is placed after **General**. Other keys under `node_tab` or `title` are refused. Adding it is compatible (an optional key), so `api` stays 1.

`command` and `module` are paths **relative to the plugin directory and inside it**: no leading `/`, no `..`, no `\`, already clean (`bin/x`, not `./bin/x` or `bin//x`). When the plugin starts, symbolic links are followed and the result must still be inside the plugin directory and be an executable regular file. `args` are passed as they are; no shell is involved.

### `test_only`

`test_only: true` marks a **fixture of the platform** that breaks on purpose ([the test plugin](test-plugin.md), #627). The `name` must contain *test only*, and the store's root helper refuses a package with this key (`test_only`), so it is installed only from a directory on a development hub. A real plugin never sets it.

### Kind, audience and capabilities

Three optional keys that say what a plugin is for and how it relates to other plugins. All three are compatible additions: `api` stays 1, and a manifest of an older release parses as it did.

- **`kind`** is what the plugin is for, a hint for the Store page: `manager` (a function of the server, a backend of a manager: a firewall, a reverse proxy), `integration` (a capability other plugins or the core use, with little of its own to show: mail) or `feature` (something a person looks at: a widget). `components` says *where* it runs; `kind` says *what for*. Adding a kind later is compatible.
- **`audience`** is who it is meant for: `admin` (the default when the key is absent, so nobody is shown a plugin by mistake) or `everyone`. It is a hint for the dashboard and **not a security boundary**: what a person may do is decided by the permissions the hub checks. A plugin with an admin page and a user-facing widget needs the audience per dashboard entry, which waits for #21; until then this key is the upper bound and the loader may only narrow it.
- **`provides` and `needs`** are **capabilities**, not plugin names: a plugin needs *sending mail*, not *the SMTP plugin* ([Capabilities](capabilities.md)).

```yaml
kind: integration
audience: admin
provides:
  - mail.send@1
needs:
  - capability: store.read@1
  - capability: sms.send@1
    optional: true          # works without it, with less
```

Each capability is a lower-case dotted name and a major version, `mail.send@1`; the same name with another major is another capability. Malformed names, a capability listed twice, and a plugin that **needs what it provides** are refused. `needs` is enforced since #518: the store refuses an install or update whose needs are not met, a removal or change that would leave another plugin without a capability, and a cycle; the supervisor does not start a plugin with an unmet need (state `unmet`).

### Permissions

Each permission has an `id` that starts with the plugin id and a dot (`docker.containers.read`), and a `description`, which is what an administrator reads before allowing it. An id may appear only once.

Permissions in the manifest are a **request**. They will become permissions that an administrator can give to roles, like the core's (#61), when plugins are installed from the dashboard (regulus-plugins#1). **Nothing enforces them yet:** a plugin can do whatever the user it runs as can do. See [Runtime](runtime.md), "Security".

### Pure hub (`pure_hub_allowed` and `memory_limit`)

- `pure_hub_allowed` (boolean, default `false`): declares that the plugin is a core infrastructure module eligible to run on a [pure hub](../decisions/redundancy/degraded/0111-agent-without-hub-and-workloads-on-hubs.md). It is a request, not a grant: on a pure hub an administrator must still approve the plugin per hub before it can be installed or started (ECO-4).
- `memory_limit` (optional string, e.g. `128M`, `1G`): declares the memory ceiling enforced for the plugin on a pure hub via the unified root helper (`MemoryMax=`). Must be a positive integer followed by `K`, `M`, or `G`.

### Resource limits (`limits`) and folder grants (`folder_grants`)

- `limits` (optional object): declares systemd resource ceilings for the plugin unit, with safe defaults (`256M` memory, `100%` CPU, `64` tasks, `100` I/O weight) applied when omitted:
  - `memory_max` (string, e.g. `256M`, `1G`): `MemoryMax=`.
  - `cpu_quota` (string, e.g. `100%`, `50%`): `CPUQuota=`.
  - `tasks_max` (integer >= 0): `TasksMax=`.
  - `io_weight` (integer 1..10000): `IOWeight=`.
- `folder_grants` (optional list): named requests for host folder access (`ReadOnlyPaths=` / `ReadWritePaths=`), which an administrator must explicitly approve before the plugin starts (ECO-4):
  - `name` (required string): 2 to 40 lower-case letters, digits, or hyphens, unique within the plugin.
  - `path` (required absolute path): forbidden host paths (`/var/lib/regulus`, `/etc/regulus`, `/proc`, `/sys`, `/dev`, `/boot`, `/run/docker.sock`, `/var/run/docker.sock`, and the other `/var/lib/regulus-*` folders) are always refused, and so is a folder that contains one of them (`/`, `/var`, `/etc`, `/run`). Spaces, control characters, quotes, backslashes and `%` are refused too.
  - `mode` (required string): `ro` (read-only) or `rw` (read-write).
  - `reason` (required bilingual text with `en` required): shown to the administrator before approval.

### The agent component

Plugins run on hubs only ([ECO-2](../principles.md), #496, #566), so `components.agent` is never started. What the validator does depends on whether the manifest is new (decision of 2026-12-16, #1060, [file](../decisions/ecosystem/plugins/1060-plugin-manifest-agent-component-refused-when-new.md)):

- **A new manifest is refused** with the error `components.agent is not supported: plugins run on hubs only, ...`. New means: `regulus plugin check`, and the store installing or updating a plugin from an index (`plugin.ParseManifest`, `plugin.Check`). Remove the component; use `components.hub`, `components.ui` or both. A manifest with only an agent component is refused for the same reason.
- **A manifest already on the machine keeps working** (UPD-4): discovery, the supervisor, the dashboard's page, repair and rollback read it with `plugin.ParseInstalledManifest`, which accepts the agent component. The hub logs a warning `components.agent is ignored: plugins run on hubs only` (`Manifest.Warnings`) each time it loads such a plugin, and starts only the hub component.

## Checking a manifest

`plugin.ParseManifest` returns the first problem it finds, with the key in the message. The tests in `internal/plugin/manifest_test.go` list what is refused. When the hub starts, a plugin with an invalid manifest is logged and skipped. The others still run.

**`regulus plugin check DIR`** runs the checks a hub or an agent makes before it runs a plugin, on a directory, without starting anything and without privileges (#500). It checks `kind`, `audience`, `provides` and `needs` too, so a plugin of another repository can be checked without keeping a copy of the rules. It is the way for another repository (regulus-plugins, a plugin of your own) to ask Regulus instead of keeping a copy of the rules: a copy drifts the day the parser accepts a new key.

```sh
regulus plugin check plugins/my-plugin            # ok: plugins/my-plugin (my-plugin 0.1.0)
regulus plugin check --json plugins/my-plugin     # {"ok": false, "key": "requires", "error": "requires: ...", ...}
regulus plugin check --built --regulus 0.4.1 plugins/my-plugin
```

- It reads `plugin.yaml` with `plugin.ParseManifest` (the same parser, so the same rules: unknown keys, the id, the version, the permissions) and stops at the **first problem**, printed with the key in it (`components.hub.command: ...`). Exit status: `0` accepted, `1` refused (or the directory cannot be read), `2` a wrong command line.
- It checks that `api` is one this Regulus speaks and that `requires` contains the Regulus release it is checked against: this binary's version by default, another with `--regulus VERSION`. A development build (`dev`) accepts any range.
- It checks the files the manifest names with the functions the supervisor and the dashboard use: a component command that exists must be a regular executable file inside the directory once links are followed; the `ui` module must exist, be a regular file inside the directory and be at most 2 MiB. **A command that does not exist is accepted** unless `--built` is given, because a source tree has no built programs yet; use `--built` on a directory that is about to be packaged.
- `--json` prints one object: `ok`, `dir`, `id`, `version`, `regulus` and, when refused, `key` (empty when the problem is the manifest as a whole) and `error`.
- It does **not** check the README, the changelog or anything a repository adds to the manifest's rules; those stay in that repository's own tooling. The tests list what it refuses: `internal/plugin/check_test.go` (the checks) and `cmd/regulus/plugin_check_test.go` (the command).

## Changing the format

The manifest is part of the plugin API (`api`). Adding an optional key is compatible. A key whose meaning changes, or a new required key, needs a new `api` version. Regulus keeps accepting the old one until `MinAPIVersion` is raised. See [Versioning](../versioning.md).

## Planned: `components.ui.page` (#719, not accepted yet)

A page of the whole fleet, not of one node: an `id`, a `title` in `en` and `it`, an `icon` from a fixed set of names and the module. The parser does not accept the key today (an unknown key is an error); it will when the page is built. See [the decision](../decisions/ecosystem/plugins/0719-fleet-wide-plugin-pages-inside-services.md).

## `notifications` (#717)

**Plugin notifications are not delivered yet.** The key is parsed and validated, and has no other effect: no permission is granted, the host creates no socket, plugins do not get `REGULUS_HOST_SOCKET` and `sdk.Notify` returns an error. A hub older than the key refuses a manifest that has it, as it refuses any unknown key, so do not add it to a published plugin until delivery exists.

The planned form, for a plugin that sends notification requests to the host (`PluginHostService.Notify`):

```yaml
notifications:
  permission: disks.notify
  max_per_hour: 60
  categories:
    - disk.health
```

- `categories` (required, non-empty): allowlist of category identifiers (`[a-z][a-z0-9._-]{0,63}`).
- `max_per_hour` (optional, default 60, max 1000): hourly rate cap the host is to enforce, dropping and auditing what exceeds it.
- `permission` (optional): permission ID associated with the plugin's notification capability. Nothing checks it yet.
