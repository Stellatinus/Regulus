# Audit of the dashboard against design v3.2 (#579)

The maintainer decides how something looks; the file is the decision ([design-system.md](design-system.md)). Earlier pull requests marked parts of v3.2 as *built* and chose layouts of their own. This page lists **every screen and state the file draws**, says what the dashboard does, **why it differs**, and puts each difference in one of four classes:

1. **A mistake**: the dashboard should match the file. One follow-up issue per group, with the rule *follow the file, no aesthetic choice of your own*.
2. **No data**: the hub has nothing to put there. The design's component is kept empty, or the slot is left out, **as the maintainer approves**.
3. **A request of the maintainer** that differs from the file (an issue he wrote; the issue is named).
4. **An addition or a choice nobody asked for**: listed for the maintainer to **keep or remove**. He decides every item here and every "no data" treatment.

Nothing was changed by writing this page. The reference since 2026-12-07 is V4 ([design-system.md](design-system.md), "Fourth version"); v3.2 stays next to it, and where V4 redraws a screen the row says so.

## How this was made, and what it is not

It was made on **2026-12-09 by reading the code, the tests and the earlier comparisons** in [design-system.md](design-system.md) against `docs/design-system/regulus-console-v3.2.html`. Since #901 it also has **side-by-side screenshots** of 20 screens, in [`design-audit/`](design-audit/): `<screen>-1440.jpg` and `<screen>-390.jpg`, V4 on the left and the dashboard on the right, both in Italian, dark theme, at 1440×900 and 390×844 (`report.json` lists them). They are made by `scripts/design-audit/capture.mjs` ([development.md](development.md), "Design audit screenshots (#901)"), so they can be made again after a change.

What they are not: the dashboard runs against the **demo fake hub** (`dashboard/demo/mock.ts`), not a real hub, so the data differs from the file's (names, counts, a store with no source) and **a difference of content is not a difference of layout**. V4 draws no light theme, so only the dark theme is compared. The dialogs and the states that need a click path (an open dialog, a running update, an error) are not captured except *new user*. Where a row says "from the code" or "compared" without a screenshot, it repeats what an earlier pull request recorded. A screenshot shows two screens next to each other; **a row is the statement of a person who looked at them**, and the maintainer has the last word.

Screens captured: dashboard, nodes (cards, compact, map), node window (general, SSH, files, disks), services (installed, store), applications, automations, admin (accounts, roles, activity, new user), settings (account, appearance, time zone, updates).

## The table

| Screen or state | In the file | In the dashboard | Class | Why they differ / what to do |
|---|---|---|---|---|
| **Notch** (top bar) | brand, the *n/m online* pill, the account menu | the same, with the live-connection states on the pill (*Connecting…*, *Reconnecting…*, *Hub unreachable*) and the stale-data line (#692) | 4 | the connection states and the stale line are not in the file |
| **Dock** | Dashboard, Nodes, Services, Admin, Settings | the same, plus *Automations* while it is switched on, and Admin behind a divider | 4 | Automations in the dock follows the file's own list; the switch is not drawn by it |
| **Nodes**, cards view | name, host, state, type, last contact | the same, and a pill when the software needs attention | 4 | the update pill is an addition |
| **Nodes**, compact list | a list view | built (#577 and the compact-view issue); [screenshot](design-audit/nodes-compact-1440.jpg) | 2 / 4 | the file's rows carry the IP and FQDN and the *APT n*, *Ubuntu* and *Mesh* tags: the agent reports no addresses and the fake hub has no pending counts (class 2). The dashboard adds a select box on each row, a *Select all visible* bar and a **+** (class 4); the row layout (icon, name, type pill, state, chevron) follows the file |
| **Nodes**, map of the mesh | the hub in the middle, nodes around it | built from the layout in `topology.ts`; the file's placement by node type (a proxy on the left, a secondary hub below) is **not** used because the hub has no node types (#164) | 2 | node types are a look kept in the browser |
| **Node window**, header | logo, name, type, state, host, last contact, close | the same, plus the **pencil** (edit name and type) | 3 | the pencil comes from #515 (the issue asks for it, and Management was removed) |
| **Node window**, header | **IP address** chip; **Ping** and **Restart** | no IP chip; no Ping | 2 | the agent reports no addresses; a node *restart and shutdown* exist (#705) but are not in the header |
| **Node window**, bar of parts | General, SSH terminal, File editor, Disks (last) | General, plugin tabs (Disks) **between General and SSH terminal**, SSH terminal, File editor | 4 | the position of Disks was chosen in #497; the file draws it last. **The maintainer decides** |
| **General**, left column | four cards (CPU, RAM, Disk, Network), the three levels, Load avg, then the Updates hub with *APT*, *Ubuntu* and *Mesh* | the four cards and the levels; the Updates hub of the node with *apt*, *Operating system* (*Check updates*, #911) and one *Regulus Mesh* card (#912) | 1 / 2 | the structure follows the file; the card of the release was a duplicate and its buttons are in the Mesh card; upgrading the release of the distribution has no backend (class 2); the cards' details (CPU model, RAM speed, WireGuard) are absent for lack of data (class 2, listed in design-system.md) |
| **General**, right column | specs (identity, hardware, mTLS), services and containers | the specs, **now split by a switch into Overview, Hardware and Security and mTLS** (#800), with the agent id masked; services as an empty state | 3 | the switch and the masked id are a request of the maintainer (#800); services wait for #508 (class 2) |
| **General**, *Physical disks* panel | not drawn (Disks is its own part) | shown by the core when the Disks plugin is not installed | 4 | #497; keep or remove |
| **General**, *Update Mesh* card, red offline banner | the file has an `offline-banner` for the updates part | the banner also explains a stale, offline, revoked or incompatible node (#436) | 4 | an addition |
| **SSH terminal** | one terminal with quick-command chips | real terminals: several at once, a tab bar, view modes, a dock, quick commands you can edit (#612) | 4 | everything beyond the one terminal and the chips is an addition |
| **File editor** | file browser and editor | drawn as the file draws it, **off**, with a note | 2 | the file side of node access is designed, not built |
| **Disks** (plugin tab) | model, serial, interface, size, S.M.A.R.T., used space, test buttons | cards with identity and moves; no S.M.A.R.T., no used space, no test buttons; a note says so | 2 | no data (#149) |
| **Log** part, search | a log console | not drawn | 2 | #508 |
| **Services**, *Installed* | a title over a grid of cards | **Plugins and Apps: a title with a count over one card per item, in the same grid** (#794, #902); Automations (a draft) | 4 | Plugins show the name, version, state, restarts, since, last error and Remove on each card; the table is gone (#902) |
| **Services**, store | header, tabs, toolbar with search and category pills, catalogue cards (*Install* or *Import*) | the same components (#576); cards are *Install* and a whole-card click for the description instead of an **i** button (#618); a **Downloaded** pill instead of All / Installed / Updates (#534); a source list; a progress bar with the step | 3 / 4 | #534 and #618 are the maintainer's; the source list and the progress bar are additions |
| **Services**, store of apps | catalogue of Docker apps | listed from the signed `regulus-apps` index (#774) | not compared | the fake hub has no store source, so the screenshot ([store](design-audit/services-store-1440.jpg)) shows only *No source configured*: the catalogue cannot be compared until the demo carries one. V4's *store in sections* is not built (#793) |
| **Automations** | designer with triggers and actions | a designer whose drafts stay in the browser and nothing runs (#476); the file's triggers and actions are examples | 2 | waits for the runtime (#476) |
| **Updates** | one card per server: cyan APT card, violet Mesh card, offline banner | the same stack; added: a toolbar, the progress of a rollout, an installation check | 4 | *Update everything of a server* (one button for every category) is not built (class 2: a decision on chaining apt and Mesh) |
| **Admin > Accounts** | the add-user form on the page | the form is a **popup opened by a +** next to *Users*, and so is the add-a-role form | 4 | #514 chose a popup; the file draws the form on the page. **The maintainer decides** |
| **Admin > Roles and permissions** | roles table | a table, a **+**, editing on the page | 4 | same as above |
| **Admin > Recent activity** | chips by category | a search bar, a square refresh icon, a **Filter** button *and* the chips together | 4 | the file has chips only; the hub-side search and filter (#565) are additions. **The maintainer decides** |
| **Settings**, sidebar and categories | V4 draws the categories | the categories of V4, with *To redesign* on those it does not draw (#863) | 3 | #863 |
| **Settings > Account** | a profile head with a photo, a name and email card, two-factor with a meter, sessions | **built** (#864): picture, first and last name, email; the meter, the sessions and the API tokens (*To redesign*) | 1 | the account menu and the Accounts table show the name and the picture since #900 (the username stays the handle; the audit log shows the username) |
| **Settings > Appearance** | three theme cards and a language choice; V4 adds a density select | **built** (#866): the three dark themes, the mode, the language, the density; the values of Obsidian OLED and Slate are mine, from the swatches | 4 | the maintainer confirms the values against the file |
| **Settings > Time zone** | (V4) a time-zone tab | drawn and marked *Not developed* (#865) | 2 | nothing depends on it yet |
| **Settings > Mesh updates** | (V4) three cards | built (#867, #868); the apt and system schedules are drawn disabled | 2 | the hub does not run that schedule |
| **Dashboard** | v3.2 did not design it; V4 draws a hero and a bento grid | **built** from V4 (#819): the welcome head, the bento grid, the picker, a Mesh health widget (#874) | 3 | not dragged or resized (the maintainer's decision, #819) |
| **Popovers and dialogs** | the file's dialogs | one `Dialog` and one `Modal` for every question (components first, #825); only *new user* is captured ([screenshot](design-audit/admin-new-user-1440.jpg)) | 4 | the file draws the add-user form on the page, the dashboard opens a popup (#514, same as the Accounts row); the other dialogs are **not compared** |
| **Light theme** | not drawn | derived from the tokens | 4 | V4 draws no light theme, so the screenshots are dark only and **the light theme is compared with nothing**; the maintainer decides whether it stays |

## What to do next (follow-up issues)

- The rows still *not compared*: the store catalogue (the demo needs a store source) and the dialogs other than *new user* (the capture script needs click paths).
- Rows with a screenshot each have a link; the older rows that say *compared* keep the pull request that recorded it, and their pictures are in `design-audit/` under the screen's name.
- Class 4 rows (the position of Disks, the popups of Admin, the chips with the filter in Recent activity, the light theme, the values of the two new themes, *Physical disks* in General, the extras of the terminal and of the store) are **the maintainer's to keep or remove**; each is a question, not an issue, until he answers. *Update everything of a server* is a class 2 decision on chaining apt and Mesh.
