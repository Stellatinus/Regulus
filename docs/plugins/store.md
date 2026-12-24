# The plugin store (design)

**Status: design, with the read side of the store client built (2026-11-26): `internal/store` and `GET /api/store` read and verify the indexes of the sources and say which versions a hub can run (see [Decisions](../decisions/ecosystem/store/2026-11-26-store-backend-read-side.md), "The store backend, read side"). **Installing, updating, removing, rolling back and pinning are built too (2026-11-26, rollback and pinning 2026-12-15), on the hubs only, with a root helper** (`regulus plugin-apply`, [Decisions](../decisions/ecosystem/store/2026-11-26-store-backend-install-update-remove.md), "The store backend, install, update and remove", and [Rollback, pinning and requirements](../decisions/ecosystem/store/0517-plugin-rollback-pin-requirements.md)). The requirements between plugins are enforced by the hub, the helper and the supervisor (#518). Not built: the automatic mode and its "needs approval" state, adding a source from the dashboard, per-plugin channels. **Nothing has run against a real signed index, a real GitHub release, or as root under systemd.** The parts marked built are implemented; the rest of this page is still design, except the manifest keys of "Requirements" and "Kinds and audiences" (`kind`, `audience`, `provides`, `needs`), which the parser accepts and validates since #464 ([Manifest](manifest.md)). It is the design that `regulus-plugins#1` (lifecycle, index, installation) and `regulus-plugins#3` (other sources) were waiting for. It follows the maintainer's decision of 2026-11-25 (see [Decisions](../decisions/ecosystem/store/2026-11-25-plugin-store-client-here-catalog-there-proposed.md), "The plugin store: the client here, the catalog there"). The parts not yet built are not to be coded before the maintainer has agreed with them, as for any new area ([AGENTS.md](../../AGENTS.md)).

> **Hub-only (#496, #566).** Plugins run on **hubs only**, and the redundant hub has the same plugins ([#496](https://github.com/Stellatinus/Regulus/issues/496), [Direction of 2026-11-26](../ui-and-apps-direction.md), `ECO-2`). The agent plugin component was removed (#566).

> **Direction of 2026-12-06 (design, #793).** The section of the dashboard that holds the store is to be renamed **Store**, open on the catalogue and cover **apps and automations** as well as plugins, with a bar *Apps · Plugins · Automations · Installed*, filters, a search bar and a place for an assistant (#802). A custom app or automation made in Regulus can be proposed to its repository, a plugin cannot be made in Regulus (#798). This page describes the plugin store; the wider section and the redesign of the interface (#584) are designed together in #793 and will get their own section here ("The Store page in the dashboard"). Nothing of it is built. See [Direction of 2026-12-06](../ui-and-apps-direction.md).

## The split

"The store" is two different things, and they live in two places:

| Where | What |
|---|---|
| **This repository (Regulus)** | The **store client**: the Store page of the dashboard, reading an index, checking its signature, checking requirements, installing, updating, rolling back and removing plugins, handing them to the agents, and the list of **sources**. The format of the index and the manifest, the plugin API, the runtime and the SDK. |
| **[regulus-plugins](https://github.com/Stellatinus/Regulus-Plugins)** | **Only plugins**, and what is needed to build and release them: their source, their CI, their releases, and the CI that writes and signs the **official index**. No code of the core. |
| **Any other repository** | The same layout and the same index format: an administrator adds its address as a **source** (third-party plugins, regulus-plugins#3). |

The official catalog is therefore **a source like any other**, only configured by default and trusted by a signing identity that is built into Regulus. A person who wants their own plugins copies the layout of regulus-plugins, publishes an index, and gives its address to a hub.

Why the official catalog is not inside this repository is in [Decisions](../decisions.md): the core's updates are trusted by the signature of this repository's release workflow, plugin tags would fill the list of core releases that every hub reads, and each plugin needs its own releases.

## The layout of regulus-plugins

```
plugins/
  <id>/                    one directory per plugin, named after its id
    plugin.yaml            the manifest ([Manifest](manifest.md))
    README.md              what it does, what it needs, how to try it
    CHANGELOG.md           one section per released version
    ...                    source, ui/, tests
  hello-world/             the test plugin (see below), removed later
scripts/                   package a plugin, check a manifest, write the index
.github/workflows/
  ci.yml                   every pull request: manifests, build, tests, for every plugin that changed
  release-plugin.yml       on a tag plugin/<id>/vX.Y.Z[-pre.N]: build, package, release
  publish-index.yml        writes, signs and publishes the indexes
README.md                  the rules below, for people
AGENTS.md                  the same, for AI agents, pointing at this page
```

Rules:

- **A directory is a plugin, and nothing else is.** No shared code between plugins (a plugin builds and is released alone). Common code belongs in the SDK, which belongs to Regulus.
- **`main` is the only long-lived branch**, as in Regulus. Work goes in by pull request, one issue each.
- **Pushing is not publishing.** Only a **tag** publishes. A plugin that has no tag is in no index, however much code it has: that is where a draft, an idea or an experiment lives. Anyone can read the code, because the repository is public, but no hub is offered it.
- **A tag is `plugin/<id>/v<version>`** (the form already proposed in [Plugins](README.md)). CI refuses a tag whose version differs from `version` in that plugin's `plugin.yaml`, a tag on a commit that is not on `main`, and a tag on a commit where CI has not passed, as the core's release workflow does ([Releases](../releases.md)).
- **Each plugin has its own version and releases** and may leave other plugins untouched for a year.
- Releases are made by a workflow (like **Publish release** in Regulus), not by typing tags, so a version always goes through its pre-releases in order. *(The workflow is part of the work, below.)*

### The test plugin

`plugins/hello-world` is a plugin that does nothing useful, on purpose: it is **healthy while its data directory is writable**, counts its starts, and *provides* one capability (`hello.greet@1`). It exists so the store can be built and tried end to end (index, install, update, rollback, removal, a requirement between two plugins) before any real plugin depends on it. A second one, `hello-guest`, that **needs** `hello.greet@1`, belongs to the tests of requirements. Both are deleted once the first real plugin is released; the index must still be able to hold a plugin that has been removed (see "Yanked and removed").

Its program cannot be released yet: the SDK is importable now (`sdk/`, #463), but a plugin that does something needs the host side (see "What blocks the work").

## Channels and versions

A plugin's version is SemVer. **Its channel comes from the version, never from a file**, with the same rule as the core ([Decisions](../decisions/project/releases/2026-11-28-releases-channels.md), "Releases and channels"):

| Channel | Version | Who is offered it |
|---|---|---|
| **stable** | `1.2.0` | everyone |
| **beta** | `1.3.0-beta.2`, `-rc.1` | a hub that follows `beta` or `alpha` |
| **alpha** | `1.3.0-alpha.1`, and any other pre-release | a hub that follows `alpha` |

There is **no `dev` channel** (the maintainer's decision, 2026-11-25). Work that is not ready for anyone lives in one of two places:

1. **a directory with no tag** in regulus-plugins: it is in no index at all (a draft, an idea). The code is public, no hub is offered it;
2. **the development repository**, for internal builds the maintainer wants to install on their own hub (below).

### The development repository

A second repository, **`Stellatinus/regulus-plugins-dev`** *(proposed name)*, with **exactly the same layout and rules** as regulus-plugins, its own CI and its own signed index. It is **not special for the store**: it is a *source* that only the maintainer adds, as a `custom` source in their own hub's configuration file, with its signing identity pinned ([Other sources and trust](#other-sources-and-trust-regulus-plugins3)). Nothing about "dev" exists in the index format, the client or the Store page; the client only knows sources.

- **A plugin starts there**, is released there as often as needed (alphas, anything), and is tried on the maintainer's own hub through the ordinary path.
- **When it is ready it is moved to regulus-plugins**: its directory is copied (history can be kept with `git subtree split` or `git filter-repo`), and its first release there is the one the public index lists. The `id` does not change.
- **The same `id` in two sources.** A hub that has both sources must not mix them. An installed plugin remembers the source it came from, updates come only from that source, and the same id offered by another source is shown as such and installed only if the administrator **changes the source** on purpose (the move from the dev repository to the official one is exactly that).
- **Why a repository and not a channel:** no special case in the client, nothing in the public index to hide, nothing that could leak into it by a wrong tag; the cost is that a plugin's history is copied once when it is promoted, and that a second signing identity and a second set of repository settings exist.
- **The development repository must be public** (a hub reads its index without credentials; plugin code is public anyway). It needs the same protections as regulus-plugins on `main` and on its signing environment, or whoever can push there can sign for the maintainer's hub.
- **Sources in the hub's configuration file** (as opposed to added on the Store page) are part of the first store, because this needs them. What waits for the isolation work is *adding a source from the dashboard*, and the allowlist for people other than the maintainer.

Other rules:

- **A hub follows a channel per source, and a plugin may follow another one.** The default is the channel the hub itself follows. An administrator can override it for one plugin (a beta of one plugin on a stable hub). The root update policy's `max_channel` ([Updates](../updates.md)) caps this too, whatever the dashboard says. *(Whether the plugin policy is the same file or another one is open, below.)*
- **0.x is allowed**; a plugin is not forced to 1.0.
- **A plugin has no stable release until it is ready.** A plugin with only alphas appears only to hubs on `alpha`, marked as such.
- **Compatibility is in the index, not found out by running.** Each version lists `api` and `requires` ([Manifest](manifest.md)); the Store page shows a version a hub cannot run as greyed out with the reason, and never installs it.

## The index

The client reads **one index per source**: a signed JSON file, small, at a fixed address, served as a static file (GitHub Pages of regulus-plugins, for example) rather than through GitHub's API, so it does not count against the 60 anonymous requests an hour that limit the core's release list (#213).

```json
{
  "format": 1,
  "source": "regulus-plugins",
  "issued_at": "2026-12-01T09:00:00Z",
  "expires": "2026-12-22T09:00:00Z",
  "plugins": [
    {
      "id": "hello-world",
      "name": "Hello world",
      "description": "Does nothing useful. For testing the store.",
      "kind": "integration",
      "audience": "admin",
      "homepage": "https://github.com/Stellatinus/Regulus-Plugins/tree/main/plugins/hello-world",
      "versions": [
        {
          "version": "0.1.0",
          "channel": "stable",
          "released_at": "2026-12-01T08:30:00Z",
          "api": 1,
          "requires": ">=0.4.0",
          "components": ["agent", "hub"],
          "provides": ["hello.greet@1"],
          "needs": [],
          "permissions": [{"id": "hello-world.greet", "description": "Say hello."}],
          "artifacts": [
            {"os": "linux", "arch": "amd64", "url": "https://github.com/.../hello-world_0.1.0_linux_amd64.tar.gz", "sha256": "…", "size": 1048576},
            {"os": "linux", "arch": "arm64", "url": "…", "sha256": "…", "size": 1040384}
          ],
          "yanked": false
        }
      ]
    }
  ]
}
```

- **It carries everything needed to decide before downloading**: compatibility, requirements, the permissions the plugin asks for (shown **before** installing, as the design in [Plugins](README.md) already says), and a checksum per file. The client never has to unpack a plugin to know what it needs.
- **Signed as the core's `latest.json` is** (#263): Sigstore keyless, the identity of the publishing workflow pinned by the client, `issued_at` and `expires` (21 days) so a replay or a frozen index is noticed, never an index older than the last one verified, and a weekly refresh. The checksums in the index are what make a downloaded file trustworthy; there is no second signature on each file, though a build-provenance attestation may be attached for people ([Releases](../releases.md)).
- **The official identity is built into Regulus**, like `update.Repository`. A workflow that publishes from a branch (not from a tag) is weaker than the core's tag identity: it needs a protected `main`, an environment with required reviewers, and two-factor authentication for whoever can approve. Without them, whoever can push to `main` can sign for every hub. This is the same warning as in [Releases](../releases.md) and it is **not set up**.
- **The format has a `format` number** and follows the rules of [Versioning](../versioning.md): a client ignores fields it does not know, and refuses a `format` it does not speak with a message.

### The pin: what it protects and what it does not (#502)

The official signing identity is **one constant** in Go (`officialSigner` and `officialIssuer` in `internal/store/service.go`): `https://github.com/Stellatinus/Regulus-Plugins/.github/workflows/publish-index.yml@refs/heads/main`, issued by `https://token.actions.githubusercontent.com`. `TestTheOfficialSigningIdentityIsPinned` fails when it is changed, so a change is a decision and not a slip. The official source is built in and cannot be shadowed or replaced by the configuration; a `custom` source carries its own `signer` and `issuer` in `plugin_sources`, and the official identity is **not** good for it (nor its identity for the official source). An index signed with a valid signature by any other identity is refused, with a message that names both: *the index is signed by another identity than the one pinned for its source: it is signed by X, and this source pins Y*.

What it protects: a workflow of another repository, another workflow of the same repository, another branch of it, or another OIDC issuer cannot sign for the hubs; the checks are on the exact certificate subject, not on a prefix.

What it does **not** protect, and why it protects less than the core's pin: it names a **branch** (`refs/heads/main`), not a tag. The core's identity names the tag of a release, which a person creates on purpose and which a protected tag rule can freeze; this one is whatever the workflow file is on `main` when it runs. Whoever can push to `main` of regulus-plugins, or edit the workflow there, can sign an index for every hub. That is why that repository needs a protected `main`, a required **All checks** and an environment with required reviewers (Stellatinus/Regulus-Plugins#7), and **until they exist the pin protects less than it seems**. Whether the official identity may later name a tag is **open**: it needs the workflow to run on a tag (a release of the index), and a hub built before the change would refuse the new identity, so it is a move with a bridge release, as below. The pin also does not say anything about a plugin's code: that is the checksum in the signed index.

**A move or a rename** of the repository, of the workflow file or of the branch changes the identity, and a hub that has the old one built in then refuses every index signed with the new one, in the same way a hub built before the move of the core cannot install its releases ([Releases](../releases.md), "Moving the repository again"). The same rule applies: never accept two identities at once as a permanent rule; build and ship a **bridge release** that accepts the new identity first (and publish the index with the old one until the hubs have it), and only then change the workflow. A hub that is not updated stops seeing new plugins (and the Store page says why) but keeps the ones it has.

### The fixture: the reader and the writer agree (#501)

Two programs must agree on one file: `pluginctl index` of regulus-plugins writes `index.json`, and `internal/store` reads it. `internal/store/testdata/index.json` is an index **made by `pluginctl index`** from invented releases (the way it was made is in `testdata/README.md`), and `internal/store/fixture_test.go` checks that the reader gives back every plugin, version, channel, compatibility, requirement, permission, artifact and checksum it holds. The same tests sign it with the virtual Sigstore of sigstore-go and the pinned identity, and check what is refused: a changed checksum or version, an unsigned index, an expired one, an unknown `format`, a replay (an older index than the last verified) and a signature of another identity. **When the format changes, make the fixture again** with the tool of regulus-plugins, update the commit named in `testdata/README.md`, and write it here. A real signature on an index that lists a plugin has not been checked yet (a `[Test]` issue asks for it).

## Requirements

A plugin can need three kinds of things, all listed in the manifest and copied to the index:

| Need | Where | Checked |
|---|---|---|
| **Regulus** | `requires` (a range of core releases) and `api` | already implemented at start; the store checks it before installing |
| **The machine** | `os` and `arch` of the artifacts | the client picks the artifact of the machine; none, no install |
| **Another plugin's feature** | `needs` (new) | when installing, updating, removing, rolling back and starting (built, #518) |

**Needs are capabilities, not plugin names.** The idea of "this plugin needs mail" is not "this plugin needs the SMTP plugin": a different plugin may send mail some other way. So a plugin **provides** capabilities and **needs** capabilities, each with a number that is the capability's *major version*:

```yaml
# plugin.yaml of the plugin that sends mail
provides:
  - mail.send@1
# plugin.yaml of a plugin that wants to send alerts by mail
needs:
  - capability: mail.send@1
  - capability: sms.send@1
    optional: true          # works without it, with less
```

`provides` and `needs` are manifest keys since #464: the parser accepts them, checks the names and the majors, refuses duplicates and a plugin that needs what it provides, and the capability names are registered in [Capabilities](capabilities.md), so two plugins do not invent two names for the same thing. A capability's major version changes only when its contract does. **The checking is built (#518):** the hub refuses an install or update that leaves a need unmet (`409 needs_unmet`), an update or rollback that stops providing a capability another installed plugin needs (`409 required_by`), a removal of the only provider (`409 required_by`) and a cycle (`409 dependency_cycle`); the root helper checks the same rules again from the installed manifests, and the supervisor does not start a plugin whose non-optional needs are unmet (state `unmet`). The Store page shows the missing capabilities and the plugins of the catalog that offer them, and keeps Install off until they are installed.

Resolution rules, for the hub, which decides for every agent:

| Action | Rule |
|---|---|
| **Install** | every non-optional `needs` must be provided by an installed plugin whose capability has the same major. If not, the store says which and offers the plugins that provide it (from the sources it knows), to be installed first, in order. It never installs a half-satisfied set. |
| **Update** | an update that would stop providing something that an installed plugin needs is **blocked**, and says which plugin depends on it. |
| **Remove** | removing a plugin that is the only provider of a capability that another plugin needs is **blocked** (this answers open question 2 of [Plugins](README.md): block, say who depends, do not remove the dependents on their own). |
| **Start** | a plugin whose needs are not met is not started and is shown as **`unmet`** with the missing capability, rather than started and left to fail. |
| **Cycles** | refused at install time, with the cycle named. |

Where a requirement is **used** (how one plugin calls what another provides) is the host side of plugins, **not designed** ([Plugins](README.md), open question 1, #261). Until then `needs` is checked at installation and start and nothing more. It is stated here so the manifest does not change twice.

## Installing, updating and removing

- **The same three modes as the core**: `manual` (tell me), `download` (download and verify, then wait), `automatic` (install in a maintenance window), with the **default `download`**, and an override **per plugin** ([Updates](../updates.md)).
- **Automatic is narrower than "newer".** Even in `automatic` mode, an update is **not** installed on its own when:
  - it is a **new major version**;
  - it asks for **more permissions** than the installed version (the administrator has approved the old set, not the new one);
  - it adds a `needs` that is not met;
  - its channel is not allowed, or the plugin is **pinned**.

  It is shown on the Store page as **needs approval**, with what changed.
- **Pin and rollback (built, #517).** A version can be pinned from the description page: updates and rollbacks are refused with `409 plugin_pinned` until it is unpinned. The previous version stays on disk and **Roll back to <version>** restores it with one confirmation; a rollback that does not become healthy is undone (the current version is put back) and the action fails with `422 rollback_unhealthy`. Removing a pinned plugin clears its pin. The pin is kept in the hub's database (`plugins.pins`), so it survives a restart and travels with the database.
- **On disk** (built): `<plugins dir>/<id>/<version>/`, `<plugins dir>/<id>/current` (a relative link naming the one that runs) and `<plugins dir>/<id>/source.json` (the source it came from). The hub still accepts the flat `<plugins dir>/<id>/plugin.yaml` of a plugin put there by hand ([Runtime](runtime.md), "The plugins directory"). The previous version stays on disk; older ones are removed.
- **Who writes the plugins directory.** The plugins directory must be owned by root ([Runtime](runtime.md), "Security"), and the hub runs as the unprivileged user `regulus`. So, as with the core, **a root helper does the installation**: `regulus plugin-apply`, started by systemd (`regulus-plugin-apply.path` and `.service`) when the hub leaves a request in `<data dir>/plugin-apply/`. **Built (2026-11-26).** The flow:
  1. The hub (`store.Installer`) picks the version and the source, downloads the package of its machine, checks its size and SHA-256 against the signed index, and puts the package, the signed index and its signature bundle in `<data dir>/plugin-store/<id>_<version>/`, then writes `request.json` (`install`, `remove` or `rollback`, plugin, version, source: nothing else) and waits for `result.json` (up to two minutes; a request nobody took is withdrawn). A rollback names no version: the helper reads `source.json` and switches to the previous version it records.
  **Through the unified root helper (#466).** Where `regulus-helper.socket` is there when the hub starts, the hub asks the same operations over it (`plugin.install`, `plugin.remove`, `plugin.repair`, `plugin.rollback`, with the plugin, version and source only) instead of leaving `request.json`; the checks below are the same code. The helper reads `data_dir`, `plugins_dir` and `plugin_sources` from `config.yaml` and `regulus.env` for every request, takes the same lock as `plugin-apply` and the core's update, and sets the modes of what it installs itself (its unit has `UMask=0077`). No drop-in of `regulus-helper.service` is needed for a custom directory, and an existing installation needs nothing new: the unit is unchanged and the behaviour is in the executable, which an update replaces. The progress of the helper's own steps is not shown on this path. `plugin-apply` and its units stay, for installations without the socket, until #1010 removes them.
  2. The helper, as root, trusts **nothing** in those directories. It verifies the **Sigstore signature of the index again** with the signer of the source (the official one is built in; a custom one is read from `plugin_sources` of the root-owned configuration file, never from the request), then the expiry, the plugin API and `requires`, the yank flag and an artifact for its machine. It copies the package into a staging directory only root can write while computing its SHA-256 and checks that against the signed index (the hub could swap the file between two reads), refuses anything unsafe in it (below), checks that `plugin.yaml` says the plugin and version the index said and that every program and module it names is in the package, then moves it to `<id>/<version>/`, switches `current` atomically and writes `source.json`.
  3. What the helper refuses in a package: an entry that is not a regular file or a directory (links, devices, FIFOs), a name that is absolute, not clean, with `..` or `\`, or outside the directory named after the plugin, a duplicate, more than 4096 entries, a file over 256 MiB, more than 512 MiB unpacked (also bounded while it is read, whatever the headers say), and setuid, setgid, sticky and group- or world-writable bits (modes become 0755 for a program, 0644 for the rest). It also refuses a plugins directory that is not owned by root or is writable by others, and a plugin that is already installed from another source or was put there by hand.
  4. The hub then reloads the plugins (`Hub.ReloadPlugins`: the supervisor reads the directory when it starts) and records the action in the audit log (`plugin_installed`, `plugin_updated`, `plugin_removed`, `plugin_rolled_back`, `plugin_pinned`, `plugin_unpinned`, `plugin_change_failed`).
  **Update** is the same install of a newer version from the source the plugin came from and no other (`source.json`); **remove** deletes `<id>/` with every version (the plugin's data directory under `plugins-data` is left, so installing it again finds its state). **A package with only a `ui` component installs and is accepted end to end** (it has no program: the Disks plugin). **Not checked by the helper:** `max_channel` of the update policy (open question 2). It does check the requirements between plugins again (#518). **Not run as root, under systemd, or against a real release**: the tests run the helper in-process as an ordinary user with the ownership check pointed at that user.
- **To agents**, the hub sends the verified plugin over the agent connection that already exists, as for the core's updates. An agent installs it through its own helper and says so in its next report.
- **Yanked and removed.** A version marked `yanked` is hidden from new installs and offered no more as an update, but **stays in the index and stays downloadable** so a rollback or a pinned hub keeps working. A plugin removed from the catalog (such as `hello-world`) keeps its past versions the same way, with `yanked` set. Deleting a release breaks rollbacks and checksums (the same lesson as #439), so it is not done.
- **A sideload** for developers: installing a package from a local file, through the same helper and the same checks except the index (a package whose checksum is not in a signed index is marked **unverified** and needs the administrator's explicit confirmation, shown in the plugin's state). It is how a build is tried on one machine without any index.

## Repair, and getting out of a stuck state (#573)

**Decision (maintainer, 2026-11-28): a stuck state is resolved from the dashboard, with a "Repair" action, not from a terminal.** A documented manual procedure exists as a last resort (below) and does not replace the action.

**Why a plugin got stuck.** The first real run found Disks installed and the store unable to remove it: `DELETE /api/store/plugins/{id}` is wrapped in `auth.RequireJSON` like every DELETE, POST and PUT, and the dashboard sent that DELETE with no body, so no `Content-Type: application/json`, so `415`. The tests missed it because their helper always sets the header. Fixed on the client: the removal sends `{}` like install and update (see [Decisions](../decisions/ecosystem/plugins/0573-removing-plugin-repairing-one.md), "Removing a plugin, and repairing one"). The server keeps requiring JSON on a DELETE: the rule protects cookies from other sites, and an exception for "a DELETE with no body" would be an exception to the rule that every change needs the header. The test that now keeps it honest sends the request as a browser does, through the real router.

**Is "installed" cached?** No. `GET /api/store` reads the plugins directory on every call (`plugin.ListInstalled`): *installed* is a plugin directory with a readable `plugin.yaml` (in `current/` or flat). **Check for plugins** (reloading the page) reads it again. The store said "installed" for ever only because the removal never succeeded, so the directory was still there. The opposite case is real, though: a directory the store cannot read as a plugin (half unpacked, `current` pointing nowhere, no `plugin.yaml`) is *not installed* to the catalogue, yet the hub shows `invalid` for it, and until #573 the store's Remove said `not_installed` for it too, a state with no way out. Remove now acts on whatever is at `<plugins dir>/<id>`.

**The states, and what Repair does.** The hub diagnoses first (`GET /api/store/plugins/{id}/diagnosis`: it reads the directory as the hub's user and changes nothing, so the dashboard can say what it found before asking for anything) and then, on `POST /api/store/plugins/{id}/repair` (same permission, step-up and progress bar as an install; the hub stays unprivileged), asks the root helper, which looks again as root and does not trust the hub's diagnosis.

| Finding (`code`) | State on disk | Repair |
|------------------|---------------|--------|
| `leftovers` | `.stage-*`, `.current-new`, `.tmp-*` in the plugin's directory (an interrupted change) | removes them |
| `current_broken` | `current` is missing, not a link, points nowhere or at a version whose `plugin.yaml` is invalid, and a valid version is on disk | points `current` at the version `source.json` names, or the newest valid one |
| `record_mismatch` | `source.json` names a version other than `current` | rewrites it with the real version (the checksum is dropped: it no longer describes what is there) |
| `bad_mode` | the plugin's directory, a version directory or `source.json` lacks the read bits for the hub's user | adds the bits, never takes any away |
| `record_missing` | `source.json` is missing or unreadable: no source can update the plugin | **reinstall** (below) |
| `no_usable_version` / `manifest_invalid` | no version with a valid `plugin.yaml` is on disk | **reinstall** |
| `not_a_directory` | a file or a link is at the plugin's place | nothing: it is not followed or removed (use Remove, or the procedure below) |
| `hand_installed` | the flat layout, no record, a valid manifest: put there by hand | nothing, and it is **healthy**: the store never repairs, updates or removes what it did not install without being asked to remove it |

**Reinstall** is what the helper cannot do alone: the hub resolves the plugin from the source recorded in `source.json`, or from the only source that offers it, downloads the package and checks its size and SHA-256 against the signed index, stages it, and only then asks the helper to remove what was left (`repair` with `reinstall`, which the helper refuses for a plugin that works or was put there by hand) and to install it. If the source cannot be reached or does not offer the plugin, nothing is removed. A healthy plugin gets no request at all. The answer lists the `findings` and the `actions` done (English text for the log; the dashboard translates the finding codes); the audit log has `plugin_repaired`. The plugin's data directory under `plugins-data` is never touched.

**The dashboard.** The description page of an installed plugin has **Repair**: it asks the hub for the diagnosis, lists what it found, and offers the repair only if something is wrong. The store's interface needs a rework (maintainer: "va decisamente rifatta"; the list and the description page do not offer the actions of an installed plugin as they should): that is a separate design issue, and this button is the minimum that gets an administrator out.

**By hand, as a last resort** (as root; the hub's user cannot write the plugins directory):

1. `ls -la /usr/local/lib/regulus/plugins/<id>` (or your `plugins_dir`): a versioned plugin has `<version>/plugin.yaml`, a `current` link naming one `<version>` directory next to it (relative, no slash) and `source.json`.
2. `readlink /usr/local/lib/regulus/plugins/<id>/current` must name a directory that exists; if not, `ln -sfn <version> current` with a version that has a `plugin.yaml` whose `id` and `version` are the plugin's.
3. `source.json` is `{"source": "<source name>", "version": "<current version>", "installed_at": "<RFC 3339>"}`; without it the store cannot update the plugin.
4. Everything the hub reads must be readable by its user: directories `0755`, files `0644`, owned by root. `chmod -R go+rX <dir>` fixes the modes.
5. Delete `.stage-*`, `.current-new` and `.tmp-*` inside the plugin's directory.
6. To remove what cannot be repaired: `rm -r /usr/local/lib/regulus/plugins/<id>`, then install it again from the store. `plugins-data/<id>` (the plugin's state) is not in that directory and stays.

## The Store page in the dashboard

`dashboard/src/StorePage.tsx`, the *Regulus Store* tab of Services. It shows what `GET /api/store` returns and nothing else.

- **A card** (#532, #618) is **one target**: a click, a tap, Enter or Space on it opens the description page (what it does, source, permissions, needs, provides, versions). Its control is an empty button stretched over the card, named *Information about <plugin>* (English and Italian); the temporary **i** button of #532 is gone. A control inside the card (Install, Update, Repair, Remove) acts on its own and does not also open the page. **Install** installs the offered version without opening that page. If the version has **permissions or needs** (the same ones the description page lists), Install first opens a confirmation that lists them and installs only after *Install <plugin>*; a version that asks for nothing is installed at once. The confirmation is never skipped, because the card is not a way around what the description page shows. **Not built yet:** the approval for permissions that *grew* in an update (#519). The requirements between plugins are built (#518): a version with an unmet need shows the missing capabilities and the plugins that offer them, and Install stays off; the confirmation shows what the offered version asks for, as the description page does.
- **An installed plugin** shows **Update** (when the offered version is newer) or **Remove** in the same place as Install. Update asks like Install does; Remove always asks and names the plugin. The description page keeps all three actions. **Remove is also on the Installed list** of Services (#596): a red button on each plugin, for people with `plugins.manage`, with the same popup, call, progress and result as here; the popup says the plugin is deleted from this hub and what it adds disappears, and a second step is needed. **A removal that another plugin needs is refused** with `409 required_by`, naming the plugins and the capabilities (#518); the popup says the hub may refuse and that the reason is shown.
- **The look** (#576) is design v3.2's: the section header with its segmented tabs, a toolbar with the search box and the kinds as category pills, the sources as a list of rows, and the catalog cards (icon, name, `v<version> · <source>`, the channel in the type badge, the description, the requirement that blocks an install, the footer with the state and the buttons). Buttons are the file's `install-btn`; Remove is its danger-ghost; the progress of a running action is the file's `update-progress-box` inside the card of the plugin (or in the description page when it is open); the description page and the confirmations are dialogs in the same components. The file's example catalogue is not copied. What the file does not draw and was added is listed in [Design system v3](../design-system.md), "The node window and the store against v3.2".
- **The Downloaded switch** (#534) replaced the *All / Installed / Updates* selector. Off shows the whole catalogue; on shows only what is **downloaded on the hub**. *Downloaded* means *installed*: the hub's API (`installed` in `GET /api/store`, read from the plugins directory) knows no plugin that is downloaded and not installed (the helper's staging directory is emptied after an install). If that changes, the switch shows installed *and* downloaded, and the card says which. It is a toggle pill in the category pills with `role="switch"` and `aria-checked`, labelled, English and Italian; its state is kept in the browser (`regulus.store.downloaded`); an empty result says *Nothing downloaded yet.*
- **Updates stay visible without their view:** the card shows *Update to X* and the **Update** action, plugins with an update are listed first, and a count (*N to update*) sits next to the switch. The **notification panel** (#533, design) is where updates will also appear; it is not built.
- **The test after an install (#567).** After the helper installs or updates and the hub reads the plugins again, the bar moves to *Testing*: the hub waits, up to 15 seconds, until the supervisor says the plugin is `running` (a plugin with a program) or `loaded` (only a page in the dashboard); `failed`, `incompatible` and `invalid` end it at once. A plugin that does not get healthy ends the install in `plugin_unhealthy` (422, with `args.state` and `args.reason`: the supervisor's own words) and the bar in *Failed: …*. An install or update that does not get healthy stays installed, and Repair and Remove are on its card; the audit log has `plugin_installed` (or `plugin_updated`) and then `plugin_change_failed`. A rollback that does not get healthy is undone (#517). The record of the last operation is still kept in memory for a minute: moving the outcomes to the notification table is decided with #533, not here. *Not verified on a real hub* (#522): the `[Test]` issue for this change.
- **A progress bar with the step** (#530). Installing, updating and removing show a bar and the text of the current step, in English and Italian: *Downloading… 40%* (a real percentage: the size comes from the signed index), *Verifying the signature and the checksum*, *Installing* and, for a removal, *Removing*. The steps after the download have no size, so the bar is indeterminate and the step has its name. It is `role="progressbar"` with `aria-valuenow` (only while the percentage is known) and `aria-valuetext`, and the step sits in a polite live region, so a screen reader hears it change. A failure ends the bar in an error state with the reason (*Failed: …*, the same texts as the refusals), and the buttons come on again; an operation that never ends cannot hold the page, because the hub gives up after two minutes (`helper_timeout`, shown as an error, #524). **The state survives a reload and is the same for every administrator**: the page asks the hub (below), quickly while something runs and every five seconds otherwise, and shows an operation it did not start (every action is off while one runs); when another administrator's operation ends, the catalog and the node window's tabs are read again.
  - **Format.** `GET /api/store/progress` (`plugins.manage`) answers `{"progress": null}` or `{"progress": {plugin, action: install|update|remove|rollback, version?, state: running|done|failed, step?, percent, code?, helper_code?, args?, message?, started_at, at}}`. `percent` is 0 to 100 while the size is known and -1 otherwise. `args` carries the parameters of a failure code (for example the missing capability of `needs_unmet`, #518). The hub keeps the operation in memory and keeps a finished one for a minute. A failure carries the codes of the install answers (`code`, and `helper_code` when the root helper refused), never text to show; `message` is English, for the log.
  - **Where the steps come from.** The hub reports *downloading* (counting the bytes it writes), then *verifying* when the package is staged. The root helper (`regulus plugin-apply`) says which step it is in by writing `progress.json` next to `request.json` and `result.json` in `<data dir>/plugin-apply/` (mode 0644, written as the result is, with the id of the request it is for): *verifying* while it checks the index and the package, *installing* while it unpacks and puts the version in place, *removing* for a removal. The hub reads it while it waits for the result and republishes it. The file is information only: if it cannot be written, the change goes on. It lives in the directory that already exists, so **an installation of the previous version needs nothing new** (the helper is the executable, which an update replaces); a hub whose helper is older shows *downloading* and then *verifying* until the result arrives.
  - **Testing and rolling back are reported:** after the helper installs, updates or rolls back, the hub moves to *Testing* while it waits for the supervisor (#567); a rollback starts in *Rolling back* and, when the previous version does not become healthy, returns to *Rolling back* while the current version is put back (#517). The description page also shows the pinned state and the **Pin version** / **Unpin** and **Roll back to <version>** actions.
- **Not verified:** the page ran in tests against a mocked hub only, as before; the helper's `progress.json` was tested with the helper run in-process, not as root under systemd (#522, #568).

## A search assistant in the Store (#802, design, future)

**Status: a design, proposed. Nothing is built, and nothing can be until AI Support ([#63](https://github.com/Stellatinus/Regulus/issues/63)) exists; the milestone is Backlog until then.** The slot is kept free next to the search box in the Store's design. The decision file is [0802](../decisions/ecosystem/store/0802-store-search-assistant-design.md).

**What the person sees.** Next to the search bar, a small assistant. The person writes **what they are looking for, in their own words**. It answers one of three things:

1. **It exists**: the entry (or the entries) of the catalogue that already does it, as ordinary Store cards, with the reason.
2. **Something similar exists**: the nearest entries, and what differs.
3. **Nothing fits**: it offers to **write the issue**, already in the right shape, for the **right repository**, and says by itself whether the need is a **plugin** (Regulus-Plugins), an **app** (Regulus-Apps) or an **automation** (Regulus-Automations). For an **app** or an **automation** that Regulus can build here (the custom app, [#797](https://github.com/Stellatinus/Regulus/issues/797); the automation designer, [#476](https://github.com/Stellatinus/Regulus/issues/476)) it offers to **build it here first** and then to propose it to the store ([#798](https://github.com/Stellatinus/Regulus/issues/798)); for a **plugin** it only writes the request, because plugins are code written outside Regulus ([Writing a plugin](writing-a-plugin.md)).

**The rules it follows** (they are the rules of AI Support, ECO-7 and SEC-13, and none is optional):

- **It never installs or runs anything.** Its output is a closed shape (`matches`, `similar`, `issue_draft`), validated against a schema; there is no field in it that starts an action. A match is a card, and installing from it is the card's own **Install**, with the confirmation of the permissions the card already shows. Text it writes is shown as text, never as markup (SEC-11).
- **It sends nothing to a model without the approval step.** Before a request leaves the hub, a screen shows **exactly what will be sent** (the person's sentence and the slice of the index text) and **to which provider**, and the person allows it once or for this conversation, or refuses (the same screen and tiers as AI Support, #63). A search without the assistant is always there and sends nothing.
- **It sees the public catalogue, not the person's machines.** What it is given is **the text of the signed indexes the hub already holds** (name, kind, short description, keywords, requirements), cut to a bounded number of entries (ENG-6), and the sentence. Not the nodes, not what is installed, not the inventory: those are separate tiers of #63 that the person may allow, and the default is no. It never reads a private source (#620) unless the person says so.
- **The model is the provider the administrator configured in AI Support** (a local model or a remote one, #63), called **from the hub**, never from the browser, because the dashboard makes no third-party request (SEC-13). There is no key of the maintainer inside Regulus and no default provider; with none configured, the slot is not drawn for anyone but administrators, who see it **locked with the reason and how to enable it** (UX-3). A remote provider's screen says that the text leaves the network.
- **The issue is a draft the person edits and submits.** Like the offer to the store (#798): Regulus **sends nothing**; it copies the text and opens the new-issue page of the right repository for the person to submit with their own account. Before it, a list says what was taken out (addresses of machines, node names, anything that looks like a secret), and the person reads the text first.

**How the first search works.** The ordinary search of the Store runs first and needs no model. The assistant is given its best candidates and only **ranks, explains the difference and drafts**; so a model that is slow, wrong or off never hides an entry from the normal search.

**How the kind is chosen and corrected.** The kind is proposed from fixed questions, written in the prompt and shown to the person with the answer: does it need **code that runs on the hub** (a page, a widget, a backend of a manager, a use of the API) → **plugin**; is it **a program that already exists as a container** to run on a server → **app**; is it **a sequence of actions on servers built from what already exists** → **automation**. The person has a selector with the three kinds, **their choice wins**, and the draft is rewritten for the repository they chose. A wrong kind costs one click, never a wrong submission.

**The templates of the three repositories.** Regulus-Apps has a form, `store-request.yml` (title `[Store request] <name>`, label `store-request`, fields: name, source, what it is, components, settings, a machine-readable block). **Regulus-Plugins and Regulus-Automations have none yet** ([Regulus-Plugins#80](https://github.com/Stellatinus/Regulus-Plugins/issues/80), [Regulus-Automations#17](https://github.com/Stellatinus/Regulus-Automations/issues/17)): each needs a form of its own (name, what it is for, what it must be allowed to do, the capabilities and permissions it would need, why nothing in the catalogue fits). The draft follows the form of the repository it is for, and the three forms are the contract: a change to one is a change here. The issue language is English, whatever the interface language (the answer on screen is bilingual, UX-1).

**Audit.** What was done, never what was said (SEC-12): an entry that an assistant request was **sent to which provider, by whom, approved how, with how many entries and bytes**, and one for the issue draft opened; **not the person's sentence and not the model's text**. *Point for the maintainer:* #63 lists "the question" among the audited things, and SEC-12 forbids typed content; this design follows SEC-12.

**Existing installations and older peers.** Everything is on the hub and in the dashboard; no agent, protocol field or file outside the executable is added, so there is nothing for `host-sync` (UPD-1) and nothing an older agent has to understand (UPD-2). A hub without AI Support shows the Store as today.

**To decide, with #63** (not here): where the model runs by default and whether the maintainer ever offers a provider (this design assumes **no**, SEC-13); the exact bound on the index text sent; the name of the permission that lets a person use the assistant; whether the "similar" step may read the descriptions of installed items when the person allows it. **Implementation issues** (after #63): the index slice and the bounded prompt; the approval screen for the Store's request; the schema and the kind rules; the issue forms in Regulus-Plugins and Regulus-Automations; the dashboard slot, with its locked state; the `[Test]` of a real provider (local first).

## Kinds and audiences

Two separate questions, two keys. Both are **optional manifest keys, accepted and validated since #464**; the Store page does not group or filter by them yet, so they are written and shown, and nothing more.

**`kind`: what a plugin is for.** Used by the Store page to group and describe, not by the runtime.

| `kind` | Meaning | Example |
|---|---|---|
| `manager` | implements a function of a server, a backend of a manager ([Managers, backends and apps](../managers-and-apps.md)) | firewall, reverse proxy, RAID |
| `integration` | provides a capability to other plugins or to the core, with little or nothing of its own to show | SMTP, a notification service, a cloud provider |
| `feature` | gives users something to look at or use | a media overview, a widget |

(`components` already says *where* a plugin runs, `agent`, `hub`, `ui`; `kind` says *what for*. The three kinds are a proposal; adding one later is compatible.)

**`audience`: who is meant to see it.** `admin` (administrators only) or `everyone` (any user who may see the server). **The default is `admin`**, so a plugin that does not say anything is never shown to ordinary users by mistake. A reverse proxy manager is `admin`; a widget of a media server is `everyone`. A plugin that has both (an admin page and a user-facing widget) needs the audience **per dashboard entry**, which depends on how the widget loader describes entries (#21); until then `audience` on the plugin is the **upper bound**, and the loader may only narrow it.

**`audience` is a hint for the dashboard, not a security boundary.** Hiding a button does not stop a request. What a user may *do* is decided on the hub by **permissions**, the plugin's permissions given to roles ([Manifest](manifest.md), "Permissions"; #61), and enforcing them is not done yet. A plugin's data and actions an ordinary user must not reach need a permission that only an administrator role holds, **checked by the hub**, however the dashboard draws it.

### An admin view and a standard view of the dashboard

What the maintainer wants is to give the dashboard to many people: administrators see everything (servers, users, updates, plugins, shell and files), the others see only the applications and the widgets meant for them. This is **a feature of the dashboard, not of the store**, and it deserves its own design issue (below). The direction proposed here, to be confirmed there:

- **A view is derived from permissions and roles**, not a second kind of account. The dashboard already shows its Administration section only to those who have the permissions for it ([Dashboard](../dashboard.md)); this extends the idea to widgets and plugin pages.
- Two named views, **Admin** and **Standard**, which a role is mapped to; a person with an administrator role can switch to the Standard view to see what others see.
- `audience` of a plugin's entries decides in which view they are *offered*; the permissions decide what works.

## Regulus-Apps and Regulus-Automations copy the index

Two more repositories exist since 2026-11-29 ([#588](https://github.com/Stellatinus/Regulus/issues/588)): [Regulus-Apps](https://github.com/Stellatinus/Regulus-Apps) and [Regulus-Automations](https://github.com/Stellatinus/Regulus-Automations). Each copies this page's layout, tag rules, channels, `yanked.txt` and signing (Sigstore, keyless, by its own `publish-index.yml` at `refs/heads/main`, valid for 21 days), so the index has the **same envelope** (`format` 1, `source`, `issued_at`, `expires`) and **a different array**: `apps` or `automations` instead of `plugins`. The differences:

- **Apps:** one package per version for every architecture (a manifest is text; the image is pulled by digest), so `artifact` is one object, not a list per OS and architecture; each version also lists `images` and `permissions`; each app has `category`, `suggested` and `upstream` (from `catalog.yaml`). See [Apps](../apps.md#the-regulus-apps-repository).
- **Automations:** text too, one package per version; the manifest is **provisional** and the engine does not exist ([Decisions](../decisions/ecosystem/automations/0588-apps-automations-repositories-exist.md), #476).

**The client reads the apps index since 2026-12-06 ([#774](https://github.com/Stellatinus/Regulus/issues/774)); it does not read the automations index yet** (#475). `store.ParseAppsIndex` validates format 1 with `apps` (same envelope rules as the plugin index), the source `regulus-apps` is **built in** with its own pinned identity (`https://github.com/Stellatinus/Regulus-Apps/.github/workflows/publish-index.yml@refs/heads/main`, a constant `appsSigner` next to `officialSigner`; a signature of the plugin repository is refused for it with the message that names both identities, and the name `regulus-apps` cannot be used by a `plugin_sources` entry), and `GET /api/store` lists its apps in `apps` (and the source, with `type: "apps"`, in `sources`), **every app is listed whatever its channel** (the maintainer's decision, 2026-12-07: an app that has only an alpha must not vanish from a hub on stable); a version on a less stable channel than the hub follows is shown as not installable, with the reason, and is never the `latest` that Install picks, so the administrator chooses the channel in Settings. Each version is checked against its `regulus` range. `POST /api/store/apps/{id}/install` downloads the package (the size and SHA-256 of the signed index are checked), reads `<id>/app.yaml` out of it and gives it to the apps service, which validates it as an **official** manifest and asks the helper, so an app of the store is refused unless every image is pinned by digest and nothing mounts a host path. The Store page shows the apps below the plugins, with **Install** after a confirmation that lists the images and permissions. **Not built:** updating an app from the store, a source of apps other than `regulus-apps` (#620), the apps `needs`, and installing on another server from the Store page (the API takes `node`, the page does not offer it yet). **Not verified:** a real signed apps index (the Pages of Regulus-Apps were not enabled when this was written, Regulus-Apps#1) and a real install on Docker. The fixture `internal/store/testdata/apps/` was made by `appctl index`, see its `README.md`.

**Automations** still have no reader. Both indexes keep one thing from before: each repository has its own signing identity, and a signature of one repository must never be accepted for another.

## Other sources and trust (regulus-plugins#3)

- **Sources are a list in the hub's configuration**: a name, an index address, a **trust level** (`official`, `custom`), the channel to follow, and for `custom` ones the **signing identity** to expect (an identity and an issuer, as in [Releases](../releases.md)).
- **An unsigned or unverifiable index is refused**, not offered with a warning: plugins run as the agent's user, and for now can read everything the agent can ([Runtime](runtime.md), "Security").
- **Adding a source is an act of trust**, and the page says so in plain words: a plugin is code that runs on the servers, and whoever signs the index decides what runs. It needs an administrator, an explicit confirmation naming the signer, and an entry in the audit log.
- **An allowlist of signers** is the same list: only the identities an administrator has added are accepted, and the official one is there from the start.
- **Isolation is the open point.** Until plugins run under a user of their own or a stricter sandbox ([Runtime](runtime.md), open question 5) and permissions are enforced, a third-party source is as dangerous as installing a program as root. Documents say it, and the work for sources other than the official one should wait for those.

## What blocks the work

1. **~~A plugin outside this repository cannot be built.~~ Done (#463).** The SDK and the plugin contract are the public Go module `github.com/Stellatinus/Regulus/sdk` (directory `sdk/`), versioned with tags `sdk/vX.Y.Z`; a plugin's `go.mod` pins it. The core's module path was not renamed. See [Decisions](../decisions/ecosystem/plugins/0463-plugin-sdk-module-own-with-own-path.md), "The plugin SDK is a module of its own", and [Writing a plugin](writing-a-plugin.md#the-sdk-for-go-githubcomstellatinusregulussdk).
2. **A plugin can only run and be healthy today** ([Plugins](README.md), open question 1). The store can install and update plugins before that, but a real plugin needs the host side (#261) and the widget loader (#21).
3. **The root helper** must learn to install plugins (above).
4. **The signing set-up** of regulus-plugins (protected `main`, environment, two-factor authentication) is a repository setting, not a file.

## Open questions

1. **The hosting of the index.** GitHub Pages is proposed because it avoids the API's rate limit; a release asset on a fixed tag is the alternative. Either needs the identity to be pinned.
2. **One plugin policy or the core's.** Does `max_channel` of `/etc/regulus/update-policy.yaml` also cap plugins, or does a plugin have its own file?
3. **Per-plugin channel override** (above) is the proposed answer; the maintainer may prefer a simpler one.
4. **Capability versions.** `@<major>` only, or a range? A major is simplest and enough until a plugin needs more.
5. **Where capability names are registered**, and who may add one.
6. **Per-entry audience**, which waits for #21.
7. **Names of the views** (Admin, Standard) and whether a role chooses its view or the permissions imply it.
8. **Does an `agent` component get a plugin that its server does not need?** The hub could install a plugin only on the agents whose manifest or an administrator's choice names them; the default is a decision for #1.

## Work to do

| Piece | Where | Milestone |
|---|---|---|
| Make the SDK and the plugin contract importable by plugins in another repository | Regulus | M6 |
| Store client design and implementation: index format and reader, signature check, sources, requirements, the Store page | Regulus (`regulus-plugins#1`) | M6 |
| Manifest: `kind`, `audience`, `needs`, versioned `provides` | Regulus | M6 |
| The root helper installs and rolls back plugins | Regulus | M6 |
| The layout, CI, release workflow and index publishing of regulus-plugins; the test plugins | regulus-plugins | M6 *(that repository has no milestones yet)* |
| Sources in the configuration file, with a pinned signer (needed for the development repository): part of the store client | Regulus | M6 |
| Adding a source from the dashboard, and the signer allowlist for people other than the maintainer (`regulus-plugins#3`) | Regulus | after isolation is designed |
| Create `regulus-plugins-dev` with the same layout and CI | the maintainer creates it; the layout comes from regulus-plugins | M6 |
| An Admin view and a Standard view of the dashboard | Regulus | M6, with #21 |
| A search assistant in the Store ([#802](https://github.com/Stellatinus/Regulus/issues/802)): designed above, built with AI Support (#63) | Regulus | Backlog |

## A hub that cannot install yet (#524)

An install needs two things on the hub's machine: `plugins_dir` in the hub's configuration, and the root helper's unit `regulus-plugin-apply.path`. An installation made before the store, or not set up by the installer, may have neither. `GET /api/store` says so in `installer.state` (`ready`, `plugins_off`, `helper_missing`; the hub looks for the unit file in `/etc/systemd/system`, `/usr/lib/systemd/system` and `/lib/systemd/system`, and does not ask systemd, so a unit that exists but is disabled still reads `ready` and ends with `helper_timeout`). The Store page then shows a notice with the command and keeps Install, Update, Repair and Remove off, in English and Italian. An update from the dashboard brings both: `regulus host-sync` (run as root after every update, `internal/hostsync`) writes the units, sets `plugins_dir` and enables the path unit; it can also be run by hand (`sudo regulus host-sync`, see [Updates](../updates.md#bringing-an-installation-up-to-date)). The page also stops waiting for an answer after five minutes and shows an error with the buttons enabled again, so a request whose answer never arrives cannot leave "Installing…" on the screen for good. **Not verified on a real machine** (the 10-minute "Installing…" of the first run was not reproduced: the cause on the page side is not known): see the `[Test]` issue opened for #524.

## The helper and the install path: what #521 settled

1. **A replayed index is refused.** The root helper keeps, in its state directory (`/var/lib/regulus-update/plugin-index-<source>.issued`), the `issued_at` of the last index it accepted for each source and refuses an older one (`not_verified`): an older signed index would bring back versions that were yanked since. The hub did this already for what it shows; the helper does not trust the hub.
2. **Leftovers are cleaned.** A `.stage-*` directory that a killed helper left in the plugins directory is removed at the next request when it is more than an hour old (a request being handled owns a young one).
3. **`ReloadPlugins` still restarts every hub plugin** (decision, not a gap): a plugin that has a program costs about 11 MB and starts in well under a second, so restarting all of them after a change keeps the supervisor simple and every plugin on the version that is on disk. Making the supervisor add or drop one plugin is a later optimisation, to be done with the cost measured on a small machine (#603).
4. **A custom `plugins_dir`** (not `/usr/local/lib/regulus/plugins`) needs a drop-in for the helper's unit, because the unit names its directories: `sudo systemctl edit regulus-plugin-apply.service` with `[Service]`, `ExecStart=` (empty, to clear the old one), `ExecStart=/usr/bin/regulus plugin-apply --data-dir /var/lib/regulus --state-dir /var/lib/regulus-update --plugins-dir /your/dir --config /etc/regulus/config.yaml` and `ReadWritePaths=/usr/local/lib/regulus /var/lib/regulus /your/dir`; the directory must be owned by root and not writable by others. `host-sync` never writes this drop-in (an administrator's choice).
5. **An existing installation gets `plugins_dir` and the helper from the update**: `regulus host-sync` (run as root after every update) writes the units, sets `REGULUS_PLUGINS_DIR` in `/etc/regulus/regulus.env` when it is not set and restarts the hub to read it (#526, #527).
6. **A window open during an install sees the change**: the hub publishes `plugins.changed` on the live stream after it reads the plugins again, and the node window's tabs read `GET /api/plugins/ui` again when it arrives, as the Plugins page already did.

*Not verified on a real machine*: the replay refusal and the leftover cleanup are tested with the helper in-process; the `[Test]` issue for the store (#522, #583) covers a real helper.
