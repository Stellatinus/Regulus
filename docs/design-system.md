# Design system v3 (the console)

The visual and structural language of the dashboard, designed by the maintainer. **The reference is `docs/design-system/regulus-console-v3.2.html`** (the earlier versions, `regulus-console-v3.1.html` and `regulus-console-v3.html`, are kept: each has screens the next does not repeat, and the changes between them are listed below): one self-contained HTML file, open it in a browser, no build step. It is the source of truth: it is not an inspiration, and the dashboard is rebuilt to look and behave like it. Where the dashboard differs, this page says why. If the file and the dashboard disagree and this page does not say why, the dashboard is wrong.

The file has example data (eight made-up nodes, a fake ping, fake updates). It is not wired to the hub. It replaces the "machine room" direction of `design-drafts/` for the dashboard shell (see [decisions.md](decisions.md), "Web UI: design system v3").

## What it is made of

| Piece | What it is | Code |
|---|---|---|
| **Tokens** | Graphite surfaces (`--bg #0e1014`, `--surface #161920`, `--surface-2 #1d212b`), text `#eef0f5`, white as the primary action, violet (`#8b5cf6`) for the mesh, green/amber/red for state. Inter and JetBrains Mono, bundled (the CSP allows no outside fonts). | `dashboard/src/styles.css` (top) |
| **Notch** | The island at the top, joined to the page edge by two concave fillets: the brand, the *n/m Online* pill and the account menu (Settings, sign out). The pill is also the connection indicator: while the live stream to the hub flows it is green and says *6/8 Online* (the hub is online, the nodes in part); while it does not it turns orange and says *Reconnecting…* (red after 60 seconds). There is no separate live-state text and no cog: Settings is in the account menu. | `Shell.tsx`, `shell.css` |
| **Dock** | The floating bar at the bottom with the sections: Dashboard, Nodes, Services, Automations (only when switched on) and, after a divider, Admin. A section that needs a permission shows only to those who hold it. Below 680 px only the icons show. | `Shell.tsx` (`Dock`) |
| **Nodes page** | One control bar (search with `/`, how many nodes are shown, filter popover, three views) and the nodes as cards, a compact list or the map of the mesh. | `NodesView.tsx`, `NodesTopology.tsx`, `topology.ts` |
| **Node window** | A node opens in a window of 90 vw x 90 vh over the page (the address `#/servers/<id>` still works and is what the cards link to). Header: logo, name, type, state, host name, last contact, an edit button (pencil) and close. Below it the bar of parts as v3.2 draws it: **General** (the default), the plugins' tabs, **SSH terminal**, **File editor**, and on the right the agent version and the days left of its certificate. | `ServerPage.tsx`, `NodeGeneral.tsx`, `NodeAccess.tsx`, `telemetry.ts` |
| **Logo library** | Seven node-type logos, drawn for Regulus: primary hub, secondary hub, compute, generic, proxy/gateway, storage/NAS, dev and AI. Each is an SVG in `currentColor`, tinted by a `role-*` class. The reference's "role library" window is not part of the dashboard: the logos are used where a node is drawn, and picked in the edit dialog. | `nodeTypes.tsx` |
| **Settings** | Behind *Settings* in the account menu (`#/settings/<category>`): a list of categories and the chosen one. Personal: *Account and security* (password, two-factor, sessions), *Appearance and language*. System: *Plugins, apps, automations* (three switches), *Network and core*, *Database*, *Metrics and telemetry* (what the hub's configuration file holds; not editable yet, #483) and *Mesh updates* (the Updates page, with `core.update`). | `SettingsPage.tsx`, `features.ts` |
| **Services** | *Installed* (the plugins of the hub; apps later, and no servers: plugins live on the hubs only) and *Regulus Store* (`StorePage.tsx`, built against `GET /api/store`: sources and the state of their index, search, filters, cards, a detail with the permissions shown before installing, versions that cannot run greyed out with the reason; **Install, Update and Remove** against the hub's lifecycle routes, with step-up, a progress bar with the current step and translated refusals; cards are `[Install] [i]`, the *All, Installed, Updates* selector is a **Downloaded** switch. **Not built:** rollback, pin, requirements between plugins, the automatic mode and "needs approval", adding a source from the page). Hidden when Plugins and Apps are both off. | `ServicesPage.tsx` |
| **Automations** | A list of automations and an editor (trigger, nodes to watch, condition, actions). For now drafts kept in this browser that do not run (#476). | `AutomationsPage.tsx` |
| **Admin** | Tabs: *Accounts* (the *Users* table with a **+** that opens the add-user popup), *Roles and permissions* (a **+** for the add-role popup), *Recent activity* (search, refresh, filter and group chips), each with its permission. Updates is no longer a tab: it is in Settings. | `Shell.tsx`, `UsersPage.tsx` |

## Third version (v3.2, 2026-11-28)

The maintainer handed over `docs/design-system/regulus-console-v3.2.html` ("Console Multiserver Mesh"). It is partly finished and will change again; it is the reference for the parts below. The file is in Italian and uses example data (made-up nodes, IPs, disks, a made-up user); none of that is fact. The **Status** column says what was done with each difference (the pull request that builds from v3.2 is described in [decisions.md](decisions.md), "Web UI: building from v3.2"). A *design* is written and waits for the maintainer: no code until it is agreed ([AGENTS.md](../AGENTS.md)).

| In v3.2 | Compared with v3.1 and the dashboard | Status | Issue |
|---|---|---|---|
| **Node window with four parts:** General, SSH terminal, File editor, **Disks** | Disks is the plugin's tab: model, serial, interface, size, state, first and last seen, identity and the moves, as cards; v3.2's S.M.A.R.T. values, used-space bar and test buttons are **not drawn** (no data, no node commands) and a note says so. The part sits between General and SSH terminal (#497), v3.2 draws it last: the maintainer decides | **built** in the plugin ([disks.md](disks.md)); S.M.A.R.T. **waits for #149** | #497, #149, #558 |
| SSH terminal with quick-command chips; File editor | v3.2 draws what they look like | **drawn as v3.2 draws them, and off** (#575): the shell, the quick commands, the input, the file browser, the upload box and the editor panel are there, every control is disabled and a note says that the feature is designed and not built; v3.2's example session and example files are not copied. The real terminal and file editor wait for the build | #236, #237 (designs, closed), #558, #575 |
| **Log search** and a list of services and containers inside the node window | the window showed neither (no data) | the **Log** part is not drawn (no data); **Services and active containers** is drawn as an empty state in the design's list (#574); both wait for data | #508 (container logs), #558, #574 |
| **Settings > Appearance:** three theme cards (Regulus Dark, Obsidian OLED, Slate) and the language choice | mode (dark, light, system) exists; colour themes do not | **design written** ([decisions.md](decisions.md), "Colour themes"), waiting; languages wait for #482; the `--faint` contrast found on the way is #571 | #516, #482 |
| **Settings > Account:** name and email | accounts have a username and a role only | **design written** ([authentication.md](authentication.md), "User profile"), waiting | #559 |
| **Admin > Recent activity:** chips by category | the page has a search bar, a square refresh icon, a filter button (account, event group) and the chips | **built**; the hub cannot filter yet, so it works on the 100 entries loaded (#565) | #514 |
| **Admin > Accounts:** the add-user form opens on the page | the form is a popup opened by a **+** at the right of *Users*, and so is the add-a-role form | **built** (v3.2 does not draw the popup) | #514 |
| **A plugin item in the dock** (AI Assistant) | decided against in design v3 (plugins live in Services) | **design written** ([plugins/README.md](plugins/README.md), "A plugin item in the dock"), waiting; the dock has no slot | #560 |
| **Services** with *Installed* and a store, catalogue cards with Install or Import | store cards are `[Install] [i]`, the selector is a **Downloaded** switch, and installing shows a progress bar with the step | **built** for plugins from the hub's API ([plugins/store.md](plugins/store.md)); the example catalogue (Docker apps, automations) is not copied. **Redrawn in the file's components** (#576): header and segmented tabs, search box and category pills, catalog cards, buttons, dialogs; see below | #532, #534, #530, #576 |
| **Services:** the plugins page lists the hubs' plugins only | the page had a *Servers* section; v3.2's file does not need it | **built**: removed (plugins live on the hubs only) | #535 |
| **Node window:** a separate *Management* section | the pencil is the only way to manage a node, and Revoke moved into it | **built** | #515 |
| **Automations** whose actions call plugins and apps on nodes | drafts only | waits for #476 | #476 |
| No notification bell | the bell is designed, not in the file | **design written** ([notifications.md](notifications.md)), waiting | #533 |

**Where v3.2 conflicts with a decision:** it shows plugins installed *on a node* (an activity line "plugin installed on node", automations that target a node with a plugin). Plugins live on the hubs only (#496, #535), so the dashboard does not draw that.

## Decisions made while building it

These follow what the maintainer said when handing over the design; the rest of the reference is copied as it is.

- **No sidebar.** The old sidebar is split in two: the notch (brand, online count, account, settings) and the dock (the views).
- **Settings is in the account menu** (second version of the design). The first version had a cog in the notch; it is gone, and so is the live-state text.
- **Dashboard stays, in the dock.** The new dashboard is not designed yet. The existing widget dashboard is the first item of the dock until then.
- **Services = plugins and apps; Plugins, Apps and Automations are switches in Settings.** The switches are kept in this browser until the hub can keep them (#474); Plugins start on, Apps and Automations off. The store of the reference is built for **plugins only**, from what the hub's API returns: its example catalogue (Docker apps, automations, Telegram bot) is not copied. Apps and automations will have repositories of their own (#475) and are not in the store page. Not verified: the page was run in a browser against a mocked `/api/store`, never against a real hub (the backend and the signed index have not run together), and the install, update and removal buttons have been exercised only against mocked answers, never against a real hub or the root helper. The install permission is assumed to be `plugins.manage` (`STORE_INSTALL_PERMISSION` in `StorePage.tsx`, the one place that names it); it must match what the hub defines.
- **Automations are drafts.** The designer is built; saving keeps the draft in this browser and nothing runs (#476). The reference's triggers and actions are examples (a Telegram bot, Plex, Stirling-PDF); the editor offers generic ones (notify, e-mail, chat, package updates, restart).
- **Admin** shows accounts, roles and activity, as in the reference; Mesh updates moved to Settings.
- **Languages** are English and Italian built in; the design wants every language as a download (#482).
- **The window of a node follows the file** (#574, #575). The parts are a bar of tabs under the header, as v3.2 draws it (an earlier build put a three-way switch in the header, which the file does not have). SSH terminal and File editor are drawn as the file draws them and are off, with a note that says they are designed ([node-access.md](node-access.md), #236, #237) and not built. Ping and Restart of the reference (in the header's file and in General's "Controllo rapido nodo" bar) are not in the window: no command can be sent to a server from the dashboard today ([dashboard.md](dashboard.md)); they come back when there is a command to send.
- **The edit button.** It changes the name shown in Regulus (kept on the hub, `servers.manage`, not for the hub's own server; the name of the machine does not change) and the node type.
- **Names:** the nodes are called by the name an administrator gave them, else their host name, else their id. The long internal name of the reference (`prometheus.ai.regulus.internal`) is shown only as the host name inside the window; names for mentioning nodes (for example `@name` for AI support) will be the node name.
- **Dark is the design.** It is the default theme; light and system stay as choices, with a light set derived from the same tokens (not designed by the maintainer).

## The node window and the store against v3.2 (#574, #575, #576)

An earlier pull request (#572) marked the node window as built where it was not and chose layouts of its own. These three issues rebuilt it **from the file** (`docs/design-system/regulus-console-v3.2.html`: `renderServerModal`, `buildNodeGeneralTabHtml`, `buildNodeSshTabHtml`, `buildNodeFilesTabHtml`, and the store section with `.catalog-card`); the class names of the file are the dashboard's (`.node-tabs-bar`, `.telemetry-card`, `.update-card`, `.specs-panel`, `.ssh-shell`, `.files-shell`, `.store-toolbar`, `.catalog-card`, `.install-btn` ...), in `shell.css`. The design's `--text-primary`, `--text-secondary`, `--text-muted`, `--bg-surface` and `--border-subtle` are this dashboard's `--ink`, `--muted`, `--faint`, `--surface` and `--line`.

**Matched:** the header; the bar of parts; General's two columns, the four metric cards with the design's thresholds, the three levels and the Load avg switch, the identity rows, the services section; the terminal and the file editor (off); the Disks tab's section head; the store's header, tabs, toolbar, cards, buttons, progress, source list and dialogs.

**Empty or left out for lack of data (the design's component is kept where it can be):**

| In v3.2 | In the dashboard | Why |
|---|---|---|
| Ping and Restart (header file and "Controllo rapido nodo" in General) | not drawn | no command can be sent to a node (the issue asks for it) |
| IP address chip in the header, and in the terminal and file editor texts | not drawn | the agent does not report addresses |
| Updates hub: *Pacchetti APT* and *Sistema Ubuntu* | not drawn; *Regulus Mesh* is | the hub has no package or OS update data |
| CPU model and RAM speed in the cards and rows | "N cores" and the total memory | the agent reports the number of CPUs and the memory, not the model |
| "Tunnel mTLS WireGuard" under Network | the received and sent rates | Regulus's tunnel is mTLS, not WireGuard, and the rates are what the hub has |
| Network urgency at 75% of a link | never urgent | the hub knows no link capacity; the history is drawn against the busiest report of the window |
| Services and active containers | empty state | #508 |
| Log part | not drawn | #508 |
| S.M.A.R.T. in Disks | the plugin's note | #149 |

**Added, not drawn by the file, and waiting for the maintainer's yes** (also listed in the pull request): the **pencil** next to the close button (the issue keeps it); the plugin tab (Disks) **between General and SSH terminal** (#497) where the file draws it last, which is the maintainer's decision; a card **Update Mesh** that opens the Updates page; the **Physical disks** panel the core shows in General while the Disks plugin is not installed (#497); the red banner (the file's `offline-banner`) that explains a node that is stale, offline, revoked or incompatible (#436); on the store, the **source list** (`.specs-panel` rows with the file's pills; the file has no sources), the **Downloaded** switch drawn as one more category pill, the **kinds** as category pills, the channel (stable or pre-release) in the place of the file's type badge (every item here is a plugin), the **Repair** and **Remove** buttons next to **Update**, the **i** button drawn as a square `install-btn`, and the progress bar drawn inside the card of the busy plugin with the file's `update-progress-box`.

**Not verified:** the screens were compared with the file at 1440 px and 390 px, dark theme, against a real hub with a real agent (node window) and against a mocked catalogue (store); the light theme is derived from the tokens and was not compared with anything.

## What the data does not give yet

The reference shows facts Regulus does not have. The dashboard leaves them out instead of inventing them:

| In the reference | In the dashboard | What is needed |
|---|---|---|
| IP address of a node (the copy chip in the header) | the host name, else the id; the chip is not drawn | the agent reports its addresses (issue) |
| Seven node types per node | the hub is the hub; every other server is *generic* unless the type picked in the edit dialog, which is a look kept **in this browser** | node types on the hub ([#164](https://github.com/Stellatinus/Regulus/issues/164), [node-types.md](node-types.md)) |
| Updates by APT, Ubuntu and Regulus Mesh | one card, **Regulus Mesh**: the agent's version, or *its version → the hub's* and *Update Mesh* (which opens the Updates page) when the agent runs an older Regulus than the hub; the APT and Ubuntu cards are not drawn | package and OS updates per node (issue) |
| Services and containers of a node, a log console | the services list is drawn as an empty state; the log part is not shown | node services and logs (#508) |
| Ping, restart | not shown | node commands (issue) |
| A person's full name and email | the username only; nothing is shown until the data exists | the profile design agreed, then a build (#559) |
| S.M.A.R.T. health, temperature, wear, hours and reallocated sectors of a disk; the test buttons | one note in the Disks tab says why | S.M.A.R.T. data from the agent (#149); node commands for the tests |
| Used space of a *physical* disk (a percentage bar) | not shown: the agent reports file systems, not disks | a design for disk use per physical disk, if wanted |
| Quick-command chips of the SSH terminal | the terminal is a placeholder | the terminal (#236) |
| Where the map puts a node (proxy left, secondary hub below) | by node type; with no types on the hub, every server hangs from the hub on the right | node types |

## Screens still to come

The new Dashboard, the corrected Settings screens the maintainer is still testing, and whatever he draws next. Parts of the second version are drafts of future features; they are built only where the hub has the data. When one arrives, add it to the table above and to the reference file or a new file next to it.
