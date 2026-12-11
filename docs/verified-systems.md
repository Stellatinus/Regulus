# Verified systems

Which operating systems Regulus has **been run on**, when, on what machine, and at which level. This is the evidence behind the [supported platforms](../README.md#supported-platforms): a system is *supported* when the releases are built for it, and *verified* when a person ran a release on it and wrote the result down. Only this page says which is which. Why: [Design decisions](decisions.md#verified-systems-three-levels-major-releases-only-and-one-issue-per-system-and-level-89).

## When a system is verified

- **On a stable major release only** (`1.0.0`, `2.0.0`), never on a minor or patch release (`1.1.0`, `1.0.1`). A minor release adds things on top of the core (features, plugins) and does not change what is under it, so it does not need a new verification; a change that touches the core's structure is a major release. The features a minor adds go into the lists below and are run at the next major verification. **No stable release exists yet**, so every run so far is on a pre-release and is *provisional*: it is written here, and the system is verified again on `1.0.0`.
- **One verification per system, architecture and level.** The architecture is **amd64** (not ARM: every x86-64 processor, Intel or AMD) or **arm64** (ARM).
- **Three levels:** **standard** (the minimum the program must do), **advanced** (the advanced functions) and **complete** (everything). Each is a list below; a level is *verified* when every line of it was run on that system and architecture.
- **Every run records:** the **kernel** (`uname -r`), the architecture (`uname -m`), each **machine** (role, physical or virtual and on what, CPU, memory, disk), the release, the date and the tester. Logs and screenshots go in the issue.

## The list

| System | Architecture | Standard | Advanced | Complete | Release | Kernel | Machines | Evidence |
|---|---|---|---|---|---|---|---|---|
| Ubuntu 26.04 LTS | amd64 | **partial**, provisional, 2026-11-24 | not run | not run | pre-releases `v0.1.0-alpha.1` (2026-10-28) and `v0.3.0-alpha.1` (2026-11-24); no stable release yet | 7.0 (reported in #89 for the first run; `uname -r` was not captured, and the second run's kernel neither) | a hub VM on Hyper-V and an agent VM (hypervisor not recorded); CPU, memory and disk not recorded | #81, #89, #443, [Verification status](decisions.md#verification-status) |

**Ubuntu 26.04 LTS amd64, standard: what was run.** The `.deb` as a fresh install and as an upgrade from `v0.1.0-alpha.1`, the unit, the built-in agent and its metrics, the update check, the dashboard and the console, a remote agent on a second machine (online, offline, online again, reconnecting after a restart of the hub). **Not run:** a fresh install of the current release, plugins, an update installed from the dashboard and its rollback on this system, `apt remove` and `purge`; the journals were not kept.

A container, CI or a cloud session is not a verification: the `.deb` was run through real `dpkg` on Ubuntu 24.04 in a container without systemd (2026-11-24) and the package lifecycle runs in CI in `ubuntu:22.04`, `24.04` and `26.04` containers, and neither puts those systems on the list.

### Still to verify

| System | Architecture | Issues (standard, advanced, complete) |
|---|---|---|
| Ubuntu 26.04 LTS | amd64 | #536, #545, #546 |
| Ubuntu 26.04 LTS | arm64 | #537, #547, #548 |
| Ubuntu 24.04 LTS | amd64 | #538, #549, #550 |
| Ubuntu 24.04 LTS | arm64 | #539, #551, #552 |
| Ubuntu 22.04 LTS | amd64 | #540, #553, #554 (also decides whether 22.04 stays) |
| Ubuntu 22.04 LTS | arm64 | #541, #555, #556 |
| Debian | amd64, arm64 | release not chosen yet (#543) |
| Windows Server | amd64 only (no ARM) | not built: Regulus releases are Linux only |
| RHEL-like (`.rpm`) | amd64, arm64 | not supported (#401) |

## Standard

The minimum the program must do. Verification of these requirements lists the system as working at the standard level.

**Machines**

- machines recorded (role, physical or virtual and on what, CPU, memory, disk)
- kernel recorded (`uname -r`) and architecture (`uname -m`)

**One node**

- `install.sh` verifies the checksum and the signature and installs the `.deb`
- `regulus.service` is active and the dashboard answers
- the setup token creates the first admin; sign in and sign out work
- the built-in agent feeds the System, CPU, Memory, Network and Disks widgets of the Dashboard and the CPU, RAM, Disk and Network cards and the identity rows of the hub's node window (#574)
- `regulus --version` and `regulus status` are correct
- the service is back after `systemctl restart regulus`
- the service is back after a reboot of the machine
- `apt remove` keeps the data; installing again starts like a first install
- `apt purge` removes the configuration and keeps the data and the user

**Several nodes**

- remote agents are turned on from the dashboard
- **Servers → Add a server**: the printed command installs and enrolls an agent on a second machine
- the agent shows online and feeds a widget
- the agent reconnects by itself after `systemctl restart regulus` on the hub
- agent machine shut down: shown offline; started: shown online
- an enrollment token used twice is refused; a wrong `--ca-fingerprint` is refused

**Updates**

- the update check reports a newer release
- the update installed from the dashboard succeeds and the hub comes back
- a rollback works

**Plugins**

- the plugin sources show as verified
- a plugin is installed from the store (the password and 2FA dialog is in front of the plugin's window and accepts the code), runs, shows in the dashboard with no "permission denied" on the plugins directory and is removed

**Inventory**

- the Inventory tab of a server (as admin) shows network, hardware, drivers, users and configuration with the time it was taken, and **Refresh now** brings a new one

**Logs**

- `journalctl -u regulus` on every machine has no unexplained error

## Advanced

- **Update several nodes at once** (#883; not run on a real machine yet): on a hub with two or more connected agents, tick them on the Nodes page and run *Update Mesh* (one confirmation) and, when apt has upgrades, *Upgrade security*; the nodes update in waves, each shows its progress and the summary names every node that was skipped or failed

- **Small-machine defaults** (#601): on a machine or a cgroup with 512 MB, the hub logs `memory limit set` at start, `regulus config list` shows a `metrics_budget` of 32 MiB, and `GOMEMLIMIT` or an explicit `metrics_budget` wins

- **Passkeys (#50; not run on a real machine yet)**: with `public_url` set to the HTTPS address of the hub on a real domain, a user adds a passkey of a phone or a laptop from **Settings → Account and security → Passkeys** (the password is asked first), sees it in the list with its dates, signs out and signs in with **Sign in with a passkey** without typing a name or a code; a second passkey on another device also works; with `passkey_policy: admins` an administrator who has a passkey cannot sign in with the password, and removing the last passkey is refused; without `public_url` the card says passkeys are off and the sign-in page shows no passkey button.

- **Configurable step-up window and role-based 2FA (#702; not run on a real machine yet)**: in **Admin → Security** (`#/users/security`), raising the step-up confirmation duration lets a user pick a longer duration (capped by the admin maximum) in the confirmation dialog, reconnecting a live terminal does not ask again, and ticking specific roles (including custom roles from `#/users/roles`) requires two-factor only for accounts in those roles; an upgraded installation keeps the 5-minute default until changed.

The advanced functions. Run after the standard level passed. Verification of these requirements lists the system as working at the advanced level.

- **Restart and shut down a node** (#705, [node power](node-power.md); not run on a real machine yet): on a connected node of an installation made before this version and updated from the dashboard, `regulus-agent-power.path` (or `regulus-power.path` on the hub's server) exists and is enabled after the update (host-sync); the restart button asks for the password, the machine restarts, the node shows *Restarting* and then connects again with no *Offline* alert; the shut down button needs the node's name typed, and the machine powers off and shows *Off*; the hub's own server asks a second time; a person without `servers.power` sees no buttons; a node that is not connected has none.

- **Apps** (#737 to #740, #748, #741, #742; not run on a real machine yet): on an installation made before this version and updated from the dashboard, `regulus-apps.path` exists and is enabled after the update (host-sync), and `regulus-agent-apps.path` on a server with an agent; the Apps page shows the runtime card; on a machine without Docker *Install Docker* names the distribution and the packages, asks for the password, installs Docker and its Compose plugin and the card turns ready (Debian, Ubuntu, Fedora); on another system it is refused with no change; *Add a custom app* with a Compose file shows the findings, installs it, and the app starts, stops, restarts and is removed keeping its data; a file with `privileged`, `network_mode: host`, a host path or `build:` is refused; a person without `apps.manage` sees no Apps page; **on a second server** chosen in the page's *Server* list the same steps work (Docker install, custom app, start, stop, remove), the card shows what that server reports, a server that is off says so and offers nothing, and a server whose agent is from the previous release says it is too old.
- **Store app on a chosen server** (#824; not run on a real machine yet): *Install* on an app of the Store asks which server; the hub without Docker is listed with "Docker is not installed" and cannot be chosen, a server with Docker can, and the app is installed there; with no server ready, Install is disabled.
- **Automated apps** (#810 to #813; not run on a real machine yet): *Add an automated app* with a public GitHub address of a project with a Compose file shows its fields, installs it, and it starts like a custom app with an *Automated* chip; a private or missing repository says so; a value typed in a field flagged private is not kept in the browser; *Request to add it to the Store* lists the flagged fields and opens GitHub's new-issue page with the text.

**Terminal**

- a terminal opened from the dashboard of a node with SSH access on: the shell works, and the quick commands and a two-step chain (*Update system*) run to the end with their exit status (#236)
- a quick-command step that ends in a comment (`echo ok # done`) or in `&` still reports its result and does not hang the chain (#682)
- three terminals in the grid and one parked in the dock keep their sessions while tabs are reordered and renamed

**Database**

- `install.sh --db-local` installs PostgreSQL, creates the role and database, and the hub runs on it
- a database on another machine with `sslmode=verify-full`
- a wrong password or a missing database stops the installer before anything changes
- `regulus db migrate --to postgres` with the hub stopped, then `regulus db switch` (or `--switch`) and the hub starts on PostgreSQL with the same accounts, sessions and enrolled agents; and back with `--to sqlite` (#124)
- Settings → Database → **Move to the other database**: the checks, the copy with the maintenance banner, the verified result, `sudo regulus db switch`, and the hub runs on the other database with the same accounts and agents (#124)

**Security**

- HTTPS listener (`tls_cert`, `tls_key`) in a browser; a replaced certificate is served without a restart
- `trusted_proxies` behind nginx and Caddy: the client address is the real one
- two-factor sign-in, a recovery code, and step-up re-authentication on a sensitive action
- users and roles: a viewer cannot do what an admin can; a viewer sees only the dashboard and the nodes in the dock, only Account and Appearance in Settings and no Disks tab in the node window, and no screen says "you do not have permission" where hiding was possible (#621, #629)
- accounts, row actions (the maintainer's decision, 2026-12-09): the actions of a row sit at the right behind a three-dot menu (*Activate account* or *Deactivate account*, *Reset password*, *Reset two-factor* when it is on, *View profile*); the menu opens with a click and closes with Escape and with a click outside; the delete is one red trash icon with the tooltip *Delete account* and asks before it deletes; *View profile* shows the names and the email of #864; in English and Italian (#915)
- an API token: bearer works, read-only by default, revoked token refused
- `regulus reset-admin` and the reset of a user's credentials
- the sign-in limit and the session lifetime

**Backup and restore**

- `regulus backup` and `regulus restore` on SQLite, with an enrolled agent
- `regulus backup` and `regulus restore` on PostgreSQL, with an enrolled agent
- a scheduled backup kept on the hub, the `pre-update` backup of an update, and the restore of a kept backup from the dashboard, on SQLite and on PostgreSQL (#651)

**Updates**

- an upgrade from the previous release keeps the users, roles, audit log and settings
- an edited `config.yaml` survives the package upgrade
- the channels: alpha, beta and stable offer what they should
- update modes: manual, download-only and automatic (Settings, Mesh updates: *download automatically* and *apply automatically* switches, the channel cards, **Check now**; the apt and system cards are drawn and disabled, #868)
- Settings follows design V4 (#863): the profile head, the two-factor switch (disabled with a reason when the hub requires it), the Time zone tab and the themes and density marked as not developed
- a rollout to several agents, and an agent that fails is judged after the stability window
- after the hub is updated from the dashboard with agents still on the old version, the Updates page (left open) and the Nodes page show them as behind and updatable without a reload, also while they have not reconnected yet (#531)
- while the hub is being updated from the dashboard (from the request until its result is recorded, the helper's health watch included), the Updates page and the node window show *update the hub first* and no active *Update Mesh* button for a server that is behind, and `POST /api/updates/rollout` answers `409` `rollout_hub_updating`; after the result (applied, or rolled back) the button is back and offers the version the hub then runs (#823; not run on a real machine yet)
- an update interrupted by a power cut is settled when the machine starts
- a rollback restores the SQLite database
- the local update policy file is respected
- an update to a less stable level (stable to alpha, stable to beta, beta to alpha) shows the warning on the Updates page and in the console's Health tab, asks for the confirmation before installing (`install.sh --version` too, which `--yes` does not answer), is never installed by the automatic mode, and the confirmation is in the audit log; an update to the same or a higher level shows nothing (#487)
- servers that run a more stable level than the hub are named once for the group before a rollout moves them (#487); the warning says in words a person reads that a server runs a more stable level (with its version, e.g. `0.4.1 beta 4`), that updating is not recommended, and offers "Force the move to a less stable release (0.4.1 beta 4 → 0.5.0 alpha 1)" with a link to what the levels mean; after the hub was updated the Nodes page shows the servers as behind by itself, with no reload
- after an update from the dashboard to a release that changed a systemd unit, Settings, Installation check names the units that differ from the ones that version ships and the command that refreshes them; after `install.sh` it says nothing (#254)
- a remote agent whose `regulus-agent-apps.path|service` are missing shows them in the node window with Repair, and Repair creates them (the Advanced line of **Units of a remote agent** in Complete; #643, #707, #791)
- on a hub that lacks `regulus-apps.path|service` (disable and delete them), Settings, Installation check lists them as missing with a Repair button; Repair creates and enables them, the page shows the result and then lists nothing, units that existed are unchanged, and a helper that was disabled on purpose stays disabled; **Repair all** and the audit entries work too (#787)
- Settings, Installation check and Database each have a **Check now**: the first reads the host check again and shows the time, the second runs the checks of `regulus db check` now and lists them (#884; see the Complete line **Database check**) (not run on a real machine)
- in the node window's Updates hub there is one Regulus Mesh card (#912): with no update it has *Check now*, which on the hub looks for a release; with an update available it has *Download and install* on the left and *Download update* on the right; once the release is downloaded it has *Install update* on the left and *Check now* on the right; both install buttons ask the confirmation, and *Download and install* installs by itself when the download ends; on another node *Check now* only reads the hub's state again (not run on a real machine)
- the operating system card of that hub has *Check updates* (#911): it refreshes the node's package lists and says how many updates the system has, how many are security updates, or that there are none, with the time of the check; it never installs anything, and the restart apt asks for is only shown (not run on a real machine)
- the Dashboard picker offers **Mesh health**: it shows the nodes online out of all and the updates waiting (the numbers match the Nodes and Updates pages), and its Open link goes to Updates; the other widgets open Nodes (#874; not run on a real machine)
- the profile (#864; not run on a real machine): in Settings, Account and security, first name, last name and email are saved and shown after a reload, and the name replaces the username as the title of the profile head; a new email asks for the password in a window of the card that stays open until it is confirmed or cancelled, and *Cancel* leaves the address unsaved with a notice; *Change photo* with a PNG and a JPEG shows the picture, a file that is not an image, over 256 KiB or over 1024 pixels is refused with a message in the page's language, *Remove photo* returns to the initials; on a hub that was running before this version the table appears when the hub restarts and every account has an empty profile; the audit log shows `profile changed` with no value in it
- the node window's General has a switch *Overview · Hardware · Security and mTLS*; the agent id is in the last, masked to its first three and last character until *Show*, matches the node's address in the browser bar, and *Copy* puts the full id in the clipboard only while shown (#800; not run on a real machine)
- the node window's Updates hub shows the system packages (apt), the operating system and Regulus Mesh of that node: *Update Mesh* updates only that node and shows its bar; an apt apply lists the packages and marks each one updated or not updated at the end; *Update all* applies the packages and then Mesh (nodes pull request, not run on a real machine)
- a node that is offline and not disabled by hand draws no real-time telemetry and no card of system packages or of the operating system in the node window, and its Regulus Mesh card keeps the offline banner with no button; its disks panel and its SSH terminal are still there, and both come back by themselves when the node reconnects (#913; not run on a real machine)
- on the Nodes page a person with `core.update` ticks several nodes (compact list and cards; select all of the filtered list; the selection stays when the filter changes and Escape clears it) and runs *Refresh list*, *Upgrade security*, *Upgrade all*, *Update Mesh* and *Update all*: each asks its confirmation (the dry run for packages, one for the group for Mesh), each ticked node shows its own bar, offline, update-only and not-reporting nodes are named as skipped and not as errors, and a summary says how many are done, failed and skipped; a person without `core.update` sees no checkbox (#883; not run on a real machine)
- Settings, Mesh updates has no per-server cards any more, and keeps the hub's own version card, the automatic-update settings and *Check now*; it looks right at 1440 px and 390 px, dark and light, in English and Italian, and so do the bar, the ticks and the node bars of the Nodes page (#883)
- the node window and the Nodes page (ticked nodes) show the system packages (apt) of the servers: the count, the security updates, held packages, "restart required" and when the lists were refreshed, matching `apt list --upgradable` on the server (#451)
- **Refresh list** runs `apt-get update` through the root helper and the numbers change; **Apply security updates** upgrades only packages from a `-security` pocket and **Apply all updates** runs `apt-get upgrade`; an apply is refused with the lists older than an hour; with two servers ticked they are done one at a time and a failure (for example a locked dpkg) stops the run
- a server updated from the dashboard to the first release with the apt helper has `regulus-apt.path` (hub) or `regulus-agent-apt.path` (agent) after `host-sync`, and an administrator who disabled it keeps it disabled
- in the apt card, **Choose packages** lists the upgradable packages with a search box and *Select security* / *Select all*; *Upgrade selected (N)* upgrades only the ticked ones after a confirmation that lists exactly them, the others stay upgradable, and the audit log has the servers and no package name (#711; Complete)
- a name that is not an upgradable package of the server (try `curl` by hand against `POST /api/updates/apt/apply`, `scope: "selected"`) is refused with 400, and a chosen upgrade that would need a new package is refused by the helper with its reason (#711; Complete)
- during an apply the node window shows "Installing X (n of N done)" and marks each package as it is finished, without a reload (#871; Complete)
- a package named `regulus` offered by a repository you add is never in the lists and is not upgraded by *Upgrade all*, *Security only* or a chosen upgrade (#683; Complete)
- no request, log or audit entry of the apt operations carries a package name chosen by the browser, and Regulus never restarts the server
- with `REGULUS_UPDATES_GITHUB_TOKEN` in `/etc/regulus/regulus.env` the hub reads the release list with the token (the request limit shows in the response headers of a check) and `regulus config` shows it masked (#447)

**Monitoring**

- a scrape of `/metrics` by a real Prometheus
- the metrics history of the last hour survives a restart of the hub
- **no gap after the hub was away** (#334): stop the hub for 10 minutes while a remote agent runs, start it again, wait a minute; the 1-hour and 24-hour charts of that server have no gap for those 10 minutes (only the 10-minute live chart shows it), the server's current values are the live ones, and the agent's log says it sent the reports it kept
- the audit log records sign-ins, changes and updates

**SSH terminal (hub and one node; not run on a real machine yet)**

- a node that ran `regulus node-access enable` shows SSH access `on` in the node window, and its first terminal opens as `regulus-ssh` after the proof of the password (the hub holds the key, encrypted; `regulus node-access disable` on the node makes the hub drop the key within a heartbeat and the terminal refuse to open)
- an operator and a viewer have no terminal (no ticket, no WebSocket), an administrator has one, and a terminal over plain HTTP from another machine is refused
- Settings, Security, *Terminal over HTTP*: off by default, so a terminal over plain HTTP from another machine is refused; turning it on asks twice (a warning, then the word HTTP typed) and then the password, after which the terminal opens over plain HTTP; turning it off refuses it again at once; the change is in the audit log; it survives a restart of the hub

**The system itself**

- disk identity: with the Disks plugin installed, its tab shows the identity, the serial, a disk moved between two servers and a contested disk; without it the core's Physical disks panel shows only device, disk, size and state (no serial, identity or moves)
- container limits (memory, CPU, swap from the cgroup) in a real Docker and LXC container
- an agent on a system without `/proc` reports what it could not read
- `regulus console` in a real terminal: Settings, Actions, the log and the reachability check
- SSH access of a node (node side only; the dashboard's terminal is verified separately): `sudo regulus node-access enable` on a machine with a running `sshd` creates the user `regulus-ssh`, the key file, the sshd drop-in and the sudoers file, **opens a test login with the new key and runs `true`** (the success line says `tested a real login as regulus-ssh`), and `ssh -i` with the key handed to the hub logs in as `regulus-ssh` while a password login does not; `regulus node-access status` says on; `disable` locks it again; on a machine whose `sshd_config` has an `AllowUsers` that excludes the account, `enable` refuses and changes nothing; a machine whose sshd drop-in is ignored fails the test login and is rolled back; a machine without systemd, with SELinux enforcing or with the `sshd` AppArmor profile in enforce mode is refused with its message and nothing changes; an sshd started by `ssh.socket` works and has no service to reload (#678, #680)

- the inventory of an agent running as the unprivileged `regulus` user: listening ports with their process where visible, packages and services, the sections that need root marked as such, and a changed machine (a new user, a new package) sent again within 5 minutes without a refresh; an operator does not see the tab, a custom role with only `inventory.system` does
- disk health (#149): on a server with a SATA and an NVMe disk, `regulus-agent-smart.path` is installed and off; the server's page says reading is not allowed, with the command; after `apt install smartmontools` and `systemctl enable --now regulus-agent-smart.path` it shows each disk's verdict, hours and temperature within 15 minutes, and a disk's history after some hours; `disk_health_read` is in the audit log

**Backup node and switching (not implemented yet: #103)**

- a redundant hub is added and keeps up with the active hub
- switching from the active hub to the backup node, and back, with the agents following
- a network split leaves one active hub at most

## Complete

Everything: all of **Standard**, all of **Advanced**, and the rest below.

- **Units of a remote agent** (#643, #707, #791): on a hub with an agent of this release, the node window and the Updates page show *all in place* for that server (not listed on the page); with the agent's `regulus-agent-apps.path|service` deleted from `/etc/systemd/system`, within a minute the node card lists them as *missing*, what each is needed for (Docker and the apps) and `sudo regulus host-sync`, and **Repair** creates and enables them as root through the agent's update helper (the card then says done and lists the changes; `journalctl -u regulus-agent-update` shows the repair); `sudo systemctl stop regulus-agent-apt.path` shows it as *installed but not active* with `sudo systemctl enable --now regulus-agent-apt.path` and no Repair button; a unit file changed in `/usr/lib/systemd/system` shows *differs* with the installer command; an agent of the previous release shows *not reported*, never *all in place*; a machine where the agent runs by hand (no `regulus-agent-update.path`) shows *not checked*; the hub's own server and an offline node have no such card; a viewer sees the list without buttons.
- on a hub that lacks `regulus-apps.path|service` (disable and delete them), Settings, Installation check lists them as missing with a Repair button; Repair creates and enables them, the page shows the result and then lists nothing, units that existed are unchanged, and a helper that was disabled on purpose stays disabled; **Repair all** and the audit entries work too (#787)
- **Restart and shut down** (#705): all of the Advanced line above on a real machine, plus: a node whose agent is from the previous release shows the buttons disabled with *the agent is too old*; a restart that does not bring the node back in 10 minutes shows *Did not come back* and the lost-node alert fires; the audit log has `node_restart_requested`, `node_shutdown_requested`, `node_power_result` and, for a refusal, `node_power_denied`; restarting the hub's own server brings the dashboard back with no stop shown.

- **Apps** (#737 to #742): all of the Advanced line above on a real machine, plus: a manifest that needs a missing runtime is not installed and says what is missing; the audit log has `apps_runtime_installed`, `app_installed`, `app_started`, `app_stopped`, `app_removed`; removing with *delete the data* needs the name typed; after a reboot an app with `unless-stopped` comes back.
- **Store app on a chosen server** (#824): the Advanced line above with a hub that has no Docker and a connected agent that has it, and with an offline agent (listed, not chosen).
- **Docker on every node** (#794 to #796; not run on a real machine yet): the Installed view shows *Apps* as a title with a count over one card per app (desktop and phone width, dark and light); a blue box lists the servers without Docker by name and says no app can be installed there, a server not connected is listed as not known; each name opens that server's install step and the dialog names `docker.io`; **reloading the page during an install** still shows *Installing Docker…*, and the card turns ready by itself when it ends, never ready while the Docker service is down
- **Hub before servers** (#823): all of the Advanced line above on a real machine with one agent a release behind, plus: with the automatic mode on and the maintenance window open, a hub update from the dashboard starts no rollout of the agent until the hub's result is `applied`; a hub update that rolls back (for example a new version that does not stay up) leaves the agent offered the version the hub runs again, never the one that failed.
- **Database check** (#884): Settings, Database, **Check now** lists engine, reachable, version supported, migrations level and TLS mode, and the list matches `sudo regulus db check` on the same machine, on SQLite and on PostgreSQL (14 and 16; with `sslmode=verify-full` the TLS line says the connection is encrypted); with a wrong password in `/etc/regulus/regulus.env`, a stopped PostgreSQL, a missing database, a schema from a newer Regulus and a PostgreSQL older than 14, the matching line fails with its text in English and in Italian, and no answer of `POST /api/database/check` (read it in the browser's network tab) contains the password, the connection string, the address or the server's own error text; a second click while a check runs says to try again; a user without `settings.view` does not see the page and the API answers `403` (not run on a real machine yet).
- **Automated apps** (#810 to #813): all of the Advanced line above on a real machine, plus: a repository with only a `Dockerfile` or only `build:` asks for an image; a `.env.example` is merged into the fields; a host path is rewritten to `./<name>` and the Docker socket mount is dropped, each with a note; the audit log shows the app as an ordinary custom app; with more than 60 anonymous GitHub requests in an hour the page says the limit was reached; the Store request text has `‹private information›` in place of every flagged value and in none of the JSON values.

**Dashboard**

- **Passkeys, in depth** (#50): two passkeys on two devices, each with its name, creation date and last use; a security key works as well as the platform authenticator; a passkey that reports a counter that does not advance is refused with `passkey_clone` in Recent activity; changing `public_url` or the host of the proxy makes the old passkeys unusable and the page says so; an admin's reset link and `regulus hub reset-admin` remove the passkeys; the Italian and English texts, in the dark and the light theme, at 1440 px and 390 px.
- every widget shows correct values; the range choice (10 minutes, 1 hour) works
- the dashboard is drawn as V4 (welcome head, bento cards); **Customize** lists the widgets with a switch each, switching on adds and off removes a card, **Reset to default** asks first, and the layout is kept after a reload (#819; not run on a real system yet)
- the SSH terminal of the node window (#236): a role without `terminal.open` sees a note and no terminal; with SSH access off on the node it shows the card with `sudo regulus node-access enable`, with the key missing or an old agent the matching card; once the node switched it on, opening a terminal asks for the password, then a shell opens and works (typing, colours, a full-screen program such as `top` or `vim`, resizing the window, 5000 lines of scrollback); the hub's CSP reports no violation in the browser console; a program that writes OSC 52 does not change the clipboard; closing from the node (switch off, shell `exit`) shows the reason and **Open again** works
- terminal tabs and views: the terminals are tabs (*Terminal 1*, *Terminal 2*); rename by double click, the pencil and F2 (Enter saves, Escape cancels, 31 characters are refused); drag a tab to reorder it, and Alt+Left and Alt+Right do the same from the keyboard; with two terminals the view is shared (side by side), with three it is single; the view switch gives shared (a grid of up to four) or single; at 390 px the view is always single and the tabs scroll; one terminal fills the whole window part at 1440 px and at 390 px, light and dark theme
- the terminal dock: dropping a tab on the dock (or the arrow on the tab) parks it as a chip; the parked session keeps running and its chip shows a dot when it prints; the button on the chip brings it back with its history intact; reordering, parking, restoring and changing the view never reconnect a terminal; names, order, view and the parked set are still there after a reload, and the terminals come back closed
- quick commands: the chips of the user (*Update system* is there after a first sign-in) run in the terminal they sit in; a chain shows *1/2*, *2/2*, waits for each step to finish before the next, stops at a failing step when *Stop on error* is on, **Stop** ends it, the command's chip ends green (all steps exited 0), yellow (a step failed but the chain went on, or it was stopped) or red (a failed step with *Stop on error*, or a timeout) and keeps the colour until something is typed, the terminal's bar shows its name (*Terminal 1*), and a step that waits for input is ended by Stop; the editor adds, renames, reorders and removes commands and steps, refuses what is over the limits with a message, and saves; a command with **Report the result** off types no `printf`, its steps are typed at once and it shows no colour or result, while a command saved before the choice still reports (#722)
- **A new email address asks for the password in its own window** (#864; not run on a real machine yet): in Settings, Account and security, a changed email and *Save* open the card's window and nothing happens in the background; the window stays open until the password is entered (with two-factor on, the code after it), a wrong password shows its reason inside the window and the window stays, *Cancel*, Escape and a click outside close it and leave the address unsaved with a notice, and *Confirm* saves and shows *Profile saved.*
- the look of the shared pieces (#848 to #852, #491; not run on a real system yet): every form (sign in, setup, password, two-factor, users and roles, Store request, automations, apps, notifications, backup, security) shows its labels, hints and errors, and a screen reader reads the label of each control; a badge is always a word with a colour (Nodes, Updates, Apps, Admin, node window); the tables of Admin, Account and Apps are one card per row on a phone, with the row actions in a menu; the tabs of Services, Admin and the node window move with the arrow keys, Home and End where they are real tabs; each dialog (confirmations, add user, add role, remove app, notification channels, quick commands, node edit, power) closes with Escape and Cancel, keeps the focus inside and gives it back, and the step-up still opens over the node window; the top bar shows no seam or inner border between its centre and its curves, in light and dark, on a desktop and on a phone, and zoomed
- Nodes page: cards, compact list and map; the node window; the pencil renames and revokes a node, and is the only place to do it (#515)
- the node window looks like design v3.2 (#574, #575): the bar of parts under the header (arrows, Home and End move between the tabs), General with the four telemetry cards (a card is highlighted above 70% of CPU or disk, 75% of memory; the levels and Load avg work), the Updates hub, the identity rows and the empty services section; the File editor is drawn and off with a note; at 1440 px and at 390 px, with a real agent, in English and Italian
- the three states of the release in the one Regulus Mesh card, and the four cards minus telemetry on an offline node (#911, #912, #913), in the dark and the light theme, in English and Italian, at 1440 px and at 390 px (not run on a real machine)
- **Turn off remote agents** (#459, #713): from Settings, Network and core the administrator turns remote agents off (after the confirmation that names the connected servers and the proof of the password), the servers disconnect and stay enrolled, a restart of the hub keeps them off, and turning them on again brings the agents back without a new token; in English and Italian
- **Agent certificate renewal** (#128, #653): after a renewal the agent has a **new key** (`agent.next.pem` appears, then `agent.key` and `agent.crt` hold the new pair after the next connection and `agent.next.pem` is gone); killing the agent right after the renewal, and during the next connection, leaves an agent that connects;
- **Agent certificate renewal** (#128): on a test hub whose clock enrolls an agent four and a half years in the past, the agent renews its certificate by itself within a day, the dashboard shows the new end date, the agent stays connected and reconnects (restart the agent) with the new certificate and no token; a revoked agent is refused; an agent whose certificate has ended is refused and enrolls again with a new token
- **Retire a server** (#391): on an agent server, revoke it in the dashboard (the agent exits and is not restarted, the log says why), run `sudo sh install.sh --uninstall` (it asks; the units are gone, the package purged, `/var/lib/regulus-agent` kept unless `--delete-data`), check `systemctl list-unit-files 'regulus*'` and `dpkg -s regulus` find nothing, then install again with a new token and see the server back; the same uninstall also works with the hub switched off
- **Alert delivery** (#414, when a channel can be made): an alert that opens, rises and resolves sends one email through a real mail server (STARTTLS and TLS, an Italian and an English channel) and one signed webhook to a real receiver that verifies the signature; a receiver that is down is retried and the dashboard is not slowed; a message that gave up shows `alert_delivery_failed` in Recent activity; today a channel can only be made through the Go API, so the run uses a test binary or waits for the channels' API
- **Alert channels API** (#650): an admin, with the proof of the password, makes an email channel and a webhook channel (`POST /api/alerts/channels`), tests each (`/test`: the message arrives; a wrong host is `502` with no reason), changes one without retyping its password, and deletes one; no answer, no log line and no audit entry holds a password, a webhook URL or a secret; Recent activity shows `alert_channel_changed`
- **ntfy channel** (#725, #726, #728): an admin makes an ntfy channel for an ntfy server of their own (the topic is shown once), subscribes the phone with the ordinary ntfy app, presses the test (the message arrives; a wrong token is refused and the error names no token, topic or host) and stops an agent (the alert arrives, priority high or urgent, in the channel's language); a minimal channel shows no server name; the ntfy server's own log shows the topic only in the body, never in a URL; the add dialog offers Automatic (off until #731) and Custom; an http address asks to type `http` before it is accepted, and an https one never does
- **Alerts API** (#415): with the default rules, a viewer lists the alerts (`GET /api/alerts`), an operator acknowledges one, an admin changes a rule, and Recent activity shows `alert_opened`, `alert_acknowledged`, `alert_rule_changed` and `alert_resolved` (the API only: the Alerts page is not built, #386)
- **Account → API tokens** (#417, #776): the card says what a token is for and links the API reference; an account with none sees an empty state with **+ Make a token**, which opens a dialog (Escape and Cancel close it, the focus goes back to the button) with a name, the permissions and the days; a user makes a token, copies the secret (shown once, gone after "I have copied it"), sees the example `curl` against this hub's address, and revokes it from the list; the list shows the creation time and the state as a badge (active, expired, revoked); in English and Italian; with `tokens.manage` the list shows everybody's tokens; a token revoked more than 30 days ago is no longer listed (not run in a browser yet)
- **Moving the database** (#124): `regulus db migrate` in both directions on a hub with a long history (audit log and metrics; note the time it took and the size), with `--check` first; a wrong password, an unreachable host, a PostgreSQL target that already has tables and a SQLite target with `regulus.db` (refused, then `--move-aside`) each stop before anything is copied; the source is unchanged afterwards (same file size and date for SQLite, same row counts for PostgreSQL); after the switch a user signed in before the move is still signed in, two-factor works (secret.key untouched), enrolled agents reconnect by themselves; `regulus db switch --to sqlite` goes back to the untouched file; the password never appears in the output, the process list or the log
- **Moving the database from the dashboard and the console** (#124): as an admin, Settings → Database → Move to the other database, in English and Italian; the checks show each line (a wrong password and a non-empty target fail there); Copy and verify asks for the password; during the copy every page shows the maintenance banner, saving anything (a layout, a setting) is refused with the maintenance message, and the agents of the fleet go offline and come back by themselves within a minute of the end without a restart; progress moves table by table; the verified result lists the tables; Prepare the switch shows `sudo regulus db switch` with a copy button, and running it restarts the hub on the other database with the same users signed in; Cancel leaves maintenance at once; an operator and a viewer do not see the card; Recent activity shows `database_migration_started`, `database_migration_verified` and `database_switch_prepared`. The same from the console's Actions tab (`d`), as root, where the switch and restart happen without the command; the password is masked while typed
- **Settings → Backup** (#418): an admin downloads a backup with a passphrase (the proof of the password is asked first), the file opens with `regulus restore` on a stopped second machine (the admin signs in, an enrolled agent connects without a new token), a wrong passphrase is refused, an operator does not see the page, and Recent activity shows `backup_created` and `backup_downloaded`; `regulus backup --with-config` as root, and the files in `restored-config/` after a restore; in English and Italian
- **Kept backups and the restore from the dashboard** (#651): in *Settings → Backup* an admin sets a passphrase and a time a few minutes ahead; the hub makes `data_dir/backups/regulus-backup-scheduled-*.rgb` (directory 0700, file 0600, owned by `regulus`) once that day, and after more days than the count keeps only the newest, with `backup_created`, `backup_deleted` (actor `system`) in Recent activity; **Make a backup now** and **Download** work and the file opens with `regulus restore`; an update from the dashboard leaves a `pre-update` file first (the last 3 kept), on SQLite and on PostgreSQL; **Restore** of a kept file (admin, step-up, the typed word) stops the hub, which comes back on the backup's data under systemd without a new PID or a `systemctl` command, the browser goes to the sign-in page, a user made after the backup is gone, an enrolled agent connects with its old credentials, `restore-old-<time>/` (and on PostgreSQL the schema `<schema>_pre_restore_<time>`) holds the previous data, Recent activity shows `backup_restore_requested` and `backup_restored`; a wrong passphrase is refused with the hub still running; `kill -9` of the hub during the restore leaves the previous data in place at the next start with `backup_restore_failed` (`interrupted`); an operator sees no Restore button; in English and Italian
- **Settings → Lab** (#598): the category exists in English and Italian, the minimum time of the welcome animation is saved in this browser (0 is off) and survives a reload; the animation itself is not built yet (#597)
- **Settings → Account and security** (#638) has the same cards as the other categories, in the dark and the light theme at 1440 px and 390 px, and the colours of badges, banners, danger buttons and the telemetry lines are readable in the light theme (#639)
- **The test plugin** (#627): on a development hub, `plugins/example-broken` installed from a directory shows the Health warning in `unhealthy`, is *restarting* then *failed* with a reason in `exit-now`, and runs again when put back to `ok`; the store refuses to install a package marked `test_only`
- **Plugin test after install** (#567): with a plugin whose program exits at once (the test-only plugin of #627, or one broken by hand), Install ends in *Failed* with the supervisor's reason after the step *Testing*, the plugin stays installed and Repair or Remove are offered; a healthy plugin passes the step
- **Plugin store without a helper** (#524): on a hub without `regulus-plugin-apply.path` the Store page says so, with `sudo regulus host-sync`, and keeps Install off; after `host-sync` it works
- **Recent activity in Italian** (#654): searching the Italian text of an event (for example *accesso non riuscito*) finds entries older than the last 100
- **SSH terminal, hub side** (docs/node-access.md, "Revision of 2026-12-02"; the tests of the hub use a fake agent and an in-process `sshd`, so none of this has run on a real system yet): on a node with `sshd` running, `sudo regulus node-access enable` makes `GET /api/agents/{id}/ssh` answer `on` within a few seconds, with no key in the answer; an administrator gets a ticket after the password proof (`POST .../terminal/ticket`), opens the WebSocket, types `whoami` (`regulus-ssh`), `sudo -n true` (works unless `--no-sudo`), resizes the window (`stty size` follows), closes, and Recent activity shows `terminal_opened` and `terminal_closed` with the reason, the seconds and the bytes and no content; a ticket works once and not after a minute; an operator, a viewer and an API token are refused; three terminals per user, four per node and twenty on the hub, and the fourth is refused; a terminal ends after 15 minutes without input, after 8 hours, at logout and when the account is disabled (at once), when the node is revoked, and when `regulus node-access disable` is run on the node (`ssh_disabled`); a changed host key of the node (reinstall `sshd` keys) is refused and audited as `host_key_mismatch`; the built-in agent of the hub's own server works the same way; a hub backup restored on a second machine still opens the terminal on a node that opted in, with no new enrollment; the terminal over plain HTTP from another machine is refused and from the hub machine itself is allowed
- **Terminal over HTTP** (Settings, Security): the category is in the list of Settings for anyone with `settings.view` and its button is disabled without `users.manage`; the two confirmations, the password step-up, the on and off states, the audit entry *terminal over HTTP changed* (detail `on` or `off`), English and Italian; with it on, a terminal opens from another machine over `http://`, and with it off the message *The terminal needs HTTPS* comes back (not run on a real machine yet)
- **Several terminals** (#612): in the node window, SSH terminal: one terminal fills the part, two are side by side, three or more get a bar to choose from, at desktop width and at 390 px; × closes one and closing the last shows the add button (the terminals are still off)
- **replay after an outage** (#334): as in Advanced, with the hub stopped 10 minutes and, separately, with the agent's network cut for 10 minutes while the hub runs (the 15-minute point of the window it fell into is made again and matches the 1-minute points); an agent started while the hub is away keeps nothing until it was connected once; an agent of the previous release and a hub of the previous release with this agent both keep working, with the gap as before
- the CPU, Memory and Network charts offer 24 hours, 7 days and 90 days (#416): after the hub has run for a while and been restarted, the 24-hour and 7-day charts still draw the time before the restart (from the stored 1-minute and 15-minute tiers), a range longer than the retention says so under the chart, and a hub with both tiers off says there is no history; in English and Italian
- Plugins page: every state is shown with its error; an invalid directory is listed as invalid; it has no section for servers (plugins live on the hubs only, #535)
- Users, Updates, Settings and Disks pages
- the node window's Updates hub looks like the updates part of design v3.2 (#451): a cyan System packages (apt) card and a violet Regulus Mesh card, in the dark and the light theme, in English and Italian, and at 390 px without a horizontal scrollbar; a server that is offline shows the banner and its buttons are disabled
- Admin: the **+** of Users and of Roles opens a popup (Escape, Cancel, a click outside and success close it, and the focus goes back to the **+**); Recent activity has the search bar, the refresh icon and the filter button, and filtering by account and by event group works, with a keyboard and on a phone width (#514); the search and the filters are applied by the hub, so an entry older than the last 100 is found, and **Load more** reads the next page (#565)
- Admin, Accounts: the row actions of the line above work on a desktop and as a card on a phone; *Reset password* is disabled for the own account and for a disabled one; *View profile* opens a dialog that closes with Escape, keeps the focus inside and gives it back; the delete asks for a second click and *Cancel* changes nothing (#915)
- the live indicator: Connecting, Reconnecting and Hub unreachable states
- Services, Installed: each plugin has a red **Remove** (only for someone with `plugins.manage`); it asks a second time, *Cancel* changes nothing, a confirmed removal shows its steps and the list is updated, and a refused one shows the reason and keeps the plugin (#596)
- modals and windows blur the page behind them (the install confirmation, the node window, the Roles popup, in dark and light), and the page behind cannot be clicked or tabbed to while one is open (#595, #611)
- telemetry charts: the dashed line, the mark and the value with its time follow the mouse, a finger and the arrow keys on the node window cards and on the widget charts, also on the one-hour history (it says *average*) (#615)
- the node window: Load avg and the telemetry level stay as set across nodes and after a reload; the Settings default (Metrics and telemetry) applies until the person changes it (#614)
- Settings, Mesh updates: drawn like the other categories, at 1440 px and 390 px, dark and light (#578); the Dashboard's Nodes widget shows the node type chosen in the edit dialog (#494); a node with no subtitle is centred in the list and the cards (#577); text contrast in both themes (#571)
- **on a real phone** (360 to 400 px, portrait and landscape, English and Italian): no sideways scroll; the top bar spans the window; the node window fits with its header and close control and its content scrolls inside; Users and Roles shows small role cards that open the details dialog; Recent activity has refresh and Filter next to the search; Nodes has the toolbar *search, Filter, +* over *count, view type*, and the compact list is one row per node (#617, #619)
- English and Italian, with no untranslated text and no broken layout
- the modes (dark, light, system); the colour themes (Regulus Dark, Obsidian OLED, Slate) and the layout density (compact, standard, relaxed) in Settings, Appearance and language: each applies at once, survives a reload, and the pages (Dashboard, Nodes, Services, Settings, a dialog, a table) stay readable on each (#866; the contrast of the tokens is tested, the look on a real screen is not)
- a phone and a tablet
- Chrome, Firefox and Safari
- keyboard use and a screen reader
- **The connection to the hub lost** (#692): with the Updates page, a node window and Recent activity open, the hub stopped (an update restarts it) for more than 60 seconds: every page keeps what it showed, the line *The connection to the hub is lost…* says it is old, the pill is red after 60 seconds, and when the hub is back the line goes and the content is read again; the automated scenario cuts the browser from the hub, not the hub process, and a page *reloaded* while the hub is down is not kept (the browser has nothing to show)
- **Updates, one confirmation** (#693): *Install*, *Update Mesh* of a server and *Update N servers* each open one dialog (Escape, a click outside and Cancel leave nothing started; the focus is on Cancel; a lower level asks for its checkbox inside the dialog), at 1440 px and 390 px, dark and light, English and Italian; there is no second prompt anywhere on the path
- **Updates right after a hub update** (#695): update a hub that has a remote server from the dashboard and watch the page without reloading, then reload: the hub shows the new version, the server shows the version it reported (with when) and the mixed-pair warning while it is behind, a server that has not reported says so, and *updated* appears only once the server reports the hub's version
- **The terminal on plain HTTP** (#710): from another machine over `http://`, the node window's terminal tab says *The terminal needs HTTPS*, shows *New terminal* off with its reason and the ways out, and a link to Settings, Security for an administrator; over `https://` (a certificate, or a trusted proxy) or from the hub machine it opens; with the switch on in Settings, Security it opens over `http://` too, and the card is not shown (it used to appear anyway, the fix of 2026-12-10)
- **The part of the node window is in the address**: General is `#/servers/<id>` with nothing after it, and the others are `#/servers/<id>/terminal`, `.../files` and `.../<plugin>` (the Disks plugin is `.../disks`); choosing a tab changes the address, a link to one opens that tab, Back moves between parts, and a part the window does not have opens General

**Plugins**

- the example plugin runs on the hub and on a remote agent
- `regulus plugin check DIR` on the example plugin accepts it, and refuses a copy with a misspelt key, with the key named in the message; `--json` prints the result (#500)
- `regulus app check DIR` on the ntfy app of Regulus-Apps accepts it, and refuses a copy with `privileged: true` with the code `refused_key`; `--json` prints the findings and the summary (Regulus-Apps#21)
- a plugin index signed by another identity than the one pinned for its source is shown by the Store as an error that names both identities, and offers no plugin (#502)
- a plugin that crashes is restarted; one that cannot start is shown as failed
- a plugin widget appears on the dashboard
- a plugin's tab (Disks) shows the plugin's own content right under the tabs, with no title line drawn by the core above it, and a plugin that fails to load still names itself in its error (#688); the interface pill of a Disks card is cyan (`--chart-disk`) in the dark and the light theme and its cards carry the card shadow, in a real frame (#674)
- the plugin store: install, update and remove from a verified source, from the card and from the description page
- the apps of the store: the Store page lists the apps of the signed `regulus-apps` index, shows the images and permissions before **Install**, and installs one (needs Docker and `apps.manage`); an apps index signed by the plugin repository's identity is shown as an error that names both identities and offers no app (#774)
- installing, updating and removing a plugin show a progress bar with the current step (downloading with a percentage, verifying, installing, removing); it reappears after a reload of the page and for a second administrator, and a failure ends in an error with its reason (#530)
- the store's **Downloaded** switch shows only what is installed, is remembered after a reload, and an update is still reachable from its card (#534)
- a store card is one target (#532, #618): a click, a tap, Enter and Space on the card open the description page, there is no **i** button in either language, and Install inside the card asks first when the plugin has permissions or needs and does not also open the page
- the store looks like design v3.2 (#576): the header and tabs, the search box and the category pills (kinds and Downloaded), the cards, the sources list, the progress inside the busy card, the description page and the confirmations; at 1440 px and at 390 px, in English and Italian
- the Disks plugin installed from the store: its tab (Dischi in Italian) appears in the node window between General and SSH terminal, shows a card for each real disk with its device, interface, model, serial, size, first and last seen and identity, the moves of disks, the note about S.M.A.R.T.; the core's Physical disks panel (device, disk, size, state only) is then not drawn; with the plugin removed, the panel is back; the installed plugin is listed on Services, Installed, as *installed* (#497)
- a plugin installed from the store is removed from the store (no "only accepts JSON" error), is gone from the plugins directory, from the node's Server page and from the store (shown as not installed), and installs again (#573)
- a plugin left half-installed (for example `current` pointing nowhere, or `source.json` deleted, set up by hand as root) is repaired from the description page's **Repair**: it lists what it found before changing anything, fixes it, and the store can update and remove the plugin again, with no terminal (#573)

**Installer**

- `install.sh` options: `--version`, `--role agent`, `--database`, `--allow-unsigned`
- an unsigned or wrongly signed release is refused
- the closing text of the installer after a first install and after an upgrade
- a hub with a `data_dir` other than `/var/lib/regulus` (set in `config.yaml` or `regulus.env` before or after the installation, #378): `sudo regulus host-sync` (or `install.sh` again, or an update from the dashboard) writes `/etc/systemd/system/regulus-update.path.d/10-regulus-data-dir.conf` and the drop-ins of the other helpers, `systemctl cat regulus-update.path` shows the new `PathExists=`, **Install** on the Updates page picks up the request and installs; until then the page shows `data_dir` as missing, **Install** is off and it names the command; a `data_dir` with a space is refused and the page says it is unsafe; an administrator's own drop-in is left alone; setting the default back removes only our files
- a local update policy that forbids the newest release (`max_channel: stable` with a beta offered, or `max_major`): the Updates page says it is this server's own policy, not a failed installation, Download and Install are off and nothing is downloaded; a rollout to a server whose policy forbids it fails that server with the policy message, in English and Italian (#378)
- the release files: every `.tar.gz`, `.deb` and `.rpm` has a `.sbom.json` next to it (SPDX), and `verify-release.yml` run on the tag rebuilds it in a clean container and reports the same hashes as `checksums.txt` (#378; not run on a real release yet)

**Console and commands**

- `regulus config`, including `config set`, and `regulus version`
- the console in English and Italian
- `regulus node-access enable`, `status`, `disable` and `disable --purge` as root on Debian or Ubuntu with `openssh-server`, and on a node without `sshd` (refuses with a clear message and changes nothing); `enable` again keeps the key, `enable --rotate` makes a new one, `enable --no-sudo` leaves no sudoers file; `sshd` keeps accepting the administrator's own logins throughout
- the console action *SSH access for the dashboard terminal* (Actions, `s`), on the hub's console and on the agent's: it asks first, naming the user `regulus-ssh`, sudo and the hub, and turns access on and off through `sudo -n regulus node-access`; in English and Italian
- the key handoff on a real agent: after `enable` the agent sends the key to the hub within one heartbeat, deletes `ssh-handoff.json` when the hub confirms, and sends it again after a reconnection if the hub never confirmed; the heartbeat reports SSH access off after `disable`
- the tunnel on a real agent: the hub's `open_tunnel` makes the agent connect to `127.0.0.1` on the port of `sshd` and relay bytes both ways; a fifth concurrent tunnel is refused; with access off the agent answers "ssh access is not enabled on this node"
- an update from the dashboard on a node where SSH access is on brings the sshd drop-in and the sudoers file up to date (`host-sync`), and creates nothing on a node where it is off

- the inventory: every section on Debian or Ubuntu and on a system with rpm; an agent older than the inventory shows "does not report one"; an offline server shows the last snapshot; the audit log has `inventory_read` and `inventory_refresh`; no password hash, key, history or environment appears in the snapshot JSON; in English and Italian
- disk health (#149) on each kind of disk: SATA HDD, SATA SSD, NVMe, SAS, a USB enclosure (no S.M.A.R.T. shown as such) and a virtual disk (likewise); a disk in standby is not woken up; a disk moved to another server keeps its history; the states without `smartctl` (`smartctl_missing`), without the units (`no_helper`, then `host-sync` writes them off) and with an agent of the previous release (`not reported`); on the hub's own server with `regulus-smart.path`; with PostgreSQL; in English and Italian
- configurable step-up confirmation window and role-based two-factor policy (#702): **Admin → Security** (`#/users/security`) sets the maximum confirmation duration (5m default on upgrades) and per-role 2FA requirement (including custom roles); the confirmation dialog lets users pick a duration up to the ceiling; live terminal reconnects do not re-prompt; in English and Italian

**HTTP API**

- `/api/openapi.yaml` is served and the endpoints answer as described

**Containers and other systems**

- an agent in a container and on a machine without systemd (runs, no updates)

## Keeping the lists current

This page is **the reference**: every test of a system follows these lists as written here, not an older copy. Every pull request that adds or changes a feature a person can use, or one that depends on the system under it, adds a line for it in the same pull request, or says why none is needed (the rule is in [AGENTS.md](../AGENTS.md)): in **Standard** if it is a minimum requirement, in **Advanced** if it is an advanced function, and always in **Complete**. The `[Test]` issues are copies made when they were opened, so a line added later is also added to the open ones. A row of the list is judged against the lists of the day it was verified; a line added after that makes the level *partial* until the line is run.

## Where the checks are tracked

The milestone **M7 System verification** holds one `[Test]` issue per system, architecture and level, each with its list as checkboxes. When all its lines are ticked on a stable major release, the row above is updated in a pull request and the issue is closed with it. A failing line keeps the level off the list until it is fixed; the failure is its own issue. To add a system, open the three issues, run them, and add the row; a system that is not built or designed yet starts with a design issue (see [AGENTS.md](../AGENTS.md)); add it to [Platforms](decisions.md#platforms) as well.
