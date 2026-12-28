# Documentation index

Find what you need by what you want to do. For what Regulus is, see the [README](../README.md).

| I want to… | Go to |
|---|---|
| install Regulus on a server | [Installation](installation.md) |
| configure the hub | [Configuration](configuration.md) |
| choose and prepare the database (SQLite or PostgreSQL) | [Database](database.md) |
| use the console or the command line | [Console and command line](console-and-cli.md) |
| manage users, roles and two-factor authentication, or recover lost credentials | [Authentication](authentication.md) |
| add other servers (remote agents) | [Remote agents](remote-agents.md), and **Servers → Add a server** in the dashboard |
| update the hub and the servers | [Updates](updates.md) |
| know how releases and channels work | [Releases](releases.md) |
| know what one more node costs the hub (memory, CPU, disk), and how to measure it again | [Footprint of a node on the hub](footprint.md) |
| see which operating systems Regulus has been run on, when and on what, and how a system gets verified | [Verified systems](verified-systems.md) |
| know which versions of hub, agents and helper work together, and what may change in the protocol | [Versioning](versioning.md) |
| know what alpha, beta and stable and the three parts of a version number mean | [Release levels](release-levels.md) |
| scrape the hub and its servers with Prometheus | [Metrics for Prometheus](metrics.md) |
| use the API | [HTTP API](http-api.md) and `internal/hub/openapi.yaml` (also served at `/api/openapi.yaml`) |
| measure the link quality between a node and the hub (design agreed, not built yet) | [Link quality](link-quality.md) |
| read how commands reach a node and the two keys for restart and shut down (design agreed, not built yet) | [Commands from the hub to a node](node-commands.md) |
| change hub settings from the dashboard, with a restart banner and rollback (design agreed, not built yet) | [Hub settings from the dashboard](hub-settings.md) |
| call the API from a script, a cron job or another tool | [API tokens](api-tokens.md) |
| learn what the dashboard offers | [Dashboard](dashboard.md) |
| browse every WebUI route, tab, modal and TUI screen | [WebUI & TUI map](ui-map.md) |
| see the look and the structure the dashboard is built to (notch, dock, nodes, tokens) | [Design system v3](design-system.md), with the reference in `design-system/regulus-console-v4.html` (v4, which contains v3.2) |
| audit every screen of the dashboard against design v3.2, class by class | [Design audit](design-audit.md) |
| understand how the parts fit together | [Architecture](architecture.md), with diagrams and the code map |
| find my way in the biggest source files | [Code map](code-map.md) |
| see how a disk keeps one identity between servers (disk identity, `inventory.read`) | [Disks](disks.md) |
| see the inventory of a server: network and ports, hardware, drivers, accounts, packages and services (`inventory.system`) | [Server inventory](inventory.md) |
| read the S.M.A.R.T. health of the disks and its history, and allow the reading on a server | [Disk health](disk-health.md) |
| look up a term | [Glossary](glossary.md) |
| read the guide to hub promotion, redundancy and failover (skeleton, not implemented) | [Hub redundancy](hub-redundancy.md) |
| see the kinds of machine in a group (hub, redundant hub, backup node, access gateway…) | [Node types](node-types.md) (design draft) |
| read the design of the Android access app and the access gateway (skeleton, not implemented) | [Regulus Access](regulus-access.md) |
| know the rules every change must respect | [Principles](principles.md) |
| understand why a choice was made | [Design decisions](decisions.md) |
| see the maintainer's direction for the dashboard, the first plugin, apps, widgets and Docker, and the issue of each point | [Direction of 2026-11-26](ui-and-apps-direction.md) |
| understand plugins: the manifest, how they run, how to write one | [Plugins](plugins/README.md), [Manifest](plugins/manifest.md), [Runtime](plugins/runtime.md), [Writing a plugin](plugins/writing-a-plugin.md), [the plugin store](plugins/store.md) |
| understand managers, backends and apps (RAID, firewall, containers, VPN, Plex and the like; design only) | [Managers, backends and apps](managers-and-apps.md) |
| read the design of virtual machines (libvirt/KVM, console only in v1; design only, after 1.0) | [Virtual machines](virtual-machines.md) |
| read the proposed design for changing a node's type and the guided installation (not implemented) | [Node type changes](node-type-changes.md) |
| read the proposed design of the web terminal and the file browser of a node (not implemented) | [Web terminal and file browser](node-access.md) |
| restart or shut down a server from its window, or switch it on with Wake-on-LAN | [Restart and shut down a node](node-power.md) |
| see open ports and the traffic map of the group (design only) | [Network visibility](network-visibility.md) |
| read the design of the automation model: cross-node requirements, `start`/`keep`/`fail` policies, closed actions, and `app-auto-update` (#803, #475) | [Automations](automations.md) |
| read the design of the automation designer: the model, the triggers, the dry run, the history and the audit | [Automation designer](automations-designer.md) |
| know how alerts will tell an administrator that a server is offline or a disk is full (design only) | [Alerts](alerts.md) |
| read the proposed design of the bell and the notification panel (design only, waiting for agreement) | [Notification panel](notifications.md) |
| know how a hub will be backed up and restored (design only) | [Hub backup and restore](backup.md) |
| read the design of apps: the manifest, the volume layout, the catalog, the Regulus-Apps repository and the lifecycle (design only) | [Apps](apps.md) |
| build and test Regulus | [Development](development.md) and [CONTRIBUTING](../CONTRIBUTING.md) |
| work on Regulus as an AI coding agent | [AGENTS.md](../AGENTS.md) |
| report a security problem | [SECURITY](../SECURITY.md) |
| see what is open | the [issues](https://github.com/Stellatinus/Regulus/issues) and the roadmap in the [README](../README.md#roadmap) |
| read the proposed design of the reachability of a node (mTLS, SSH and ping; not implemented) | [Node reachability](node-reachability.md) |

Every new page under `docs/` is added to this table in the same pull request. Documents are in English; only the GUI is bilingual (see [CONTRIBUTING](../CONTRIBUTING.md)).
