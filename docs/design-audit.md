# Audit of the dashboard against design v3.2 (#579)

The maintainer decides how something looks; the file is the decision ([design-system.md](design-system.md)). Earlier pull requests marked parts of v3.2 as *built* and chose layouts of their own. This page lists **every screen and state the file draws**, says what the dashboard does, **why it differs**, and puts each difference in one of four classes:

1. **A mistake**: the dashboard should match the file. One follow-up issue per group, with the rule *follow the file, no aesthetic choice of your own*.
2. **No data**: the hub has nothing to put there. The design's component is kept empty, or the slot is left out, **as the maintainer approves**.
3. **A request of the maintainer** that differs from the file (an issue he wrote; the issue is named).
4. **An addition or a choice nobody asked for**: listed for the maintainer to **keep or remove**. He decides every item here and every "no data" treatment.

Nothing was changed by writing this page. The reference since 2026-12-07 is V4 ([design-system.md](design-system.md), "Fourth version"); v3.2 stays next to it, and where V4 redraws a screen the row says so.

## How this was made, and what it is not

It was made on **2026-12-09 by reading the code, the tests and the earlier comparisons** in [design-system.md](design-system.md) against `docs/design-system/regulus-console-v3.2.html`. **It has no side-by-side screenshots** (1440 px and 390 px, dark) of each screen, which the issue asks for: that needs the dashboard running against a hub with data next to the file, and was not done. Where a row says "compared" it repeats what an earlier pull request recorded; where it says "from the code" nobody has looked at the pixels. Until the screenshots exist, **no row below is a statement that two screens look the same**.

## The table

| Screen or state | In the file | In the dashboard | Class | Why they differ / what to do |
|---|---|---|---|---|
| **Notch** (top bar) | brand, the *n/m online* pill, the account menu | the same, with the live-connection states on the pill (*Connecting…*, *Reconnecting…*, *Hub unreachable*) and the stale-data line (#692) | 4 | the connection states and the stale line are not in the file |
| **Dock** | Dashboard, Nodes, Services, Admin, Settings | the same, plus *Automations* while it is switched on, and Admin behind a divider | 4 | Automations in the dock follows the file's own list; the switch is not drawn by it |
| **Nodes**, cards view | name, host, state, type, last contact | the same, and a pill when the software needs attention | 4 | the update pill is an addition |
| **Nodes**, compact list | a list view | built (#577 and the compact-view issue) | not compared | needs screenshots |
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
| **Services**, *Installed* | a title over a grid of cards | Plugins: a title and a table in a panel; **Apps: a title with a count over one card per app** (#794); Automations (a draft) | 1 | Plugins is still a table in a panel, not the file's grid of cards: **a mistake to fix** (follow-up) |
| **Services**, store | header, tabs, toolbar with search and category pills, catalogue cards (*Install* or *Import*) | the same components (#576); cards are *Install* and a whole-card click for the description instead of an **i** button (#618); a **Downloaded** pill instead of All / Installed / Updates (#534); a source list; a progress bar with the step | 3 / 4 | #534 and #618 are the maintainer's; the source list and the progress bar are additions |
| **Services**, store of apps | catalogue of Docker apps | listed from the signed `regulus-apps` index (#774) | not compared | needs screenshots; V4's *store in sections* is not built (#793) |
| **Automations** | designer with triggers and actions | a designer whose drafts stay in the browser and nothing runs (#476); the file's triggers and actions are examples | 2 | waits for the runtime (#476) |
| **Updates** | one card per server: cyan APT card, violet Mesh card, offline banner | the same stack; added: a toolbar, the progress of a rollout, an installation check | 4 | *Update everything of a server* (one button for every category) is not built (class 2: a decision on chaining apt and Mesh) |
| **Admin > Accounts** | the add-user form on the page | the form is a **popup opened by a +** next to *Users*, and so is the add-a-role form | 4 | #514 chose a popup; the file draws the form on the page. **The maintainer decides** |
| **Admin > Roles and permissions** | roles table | a table, a **+**, editing on the page | 4 | same as above |
| **Admin > Recent activity** | chips by category | a search bar, a square refresh icon, a **Filter** button *and* the chips together | 4 | the file has chips only; the hub-side search and filter (#565) are additions. **The maintainer decides** |
| **Settings**, sidebar and categories | V4 draws the categories | the categories of V4, with *To redesign* on those it does not draw (#863) | 3 | #863 |
| **Settings > Account** | a profile head with a photo, a name and email card, two-factor with a meter, sessions | **built** (#864): picture, first and last name, email; the meter, the sessions and the API tokens (*To redesign*) | 1 | the account menu and the Accounts table still show the username only |
| **Settings > Appearance** | three theme cards and a language choice; V4 adds a density select | **built** (#866): the three dark themes, the mode, the language, the density; the values of Obsidian OLED and Slate are mine, from the swatches | 4 | the maintainer confirms the values against the file |
| **Settings > Time zone** | (V4) a time-zone tab | drawn and marked *Not developed* (#865) | 2 | nothing depends on it yet |
| **Settings > Mesh updates** | (V4) three cards | built (#867, #868); the apt and system schedules are drawn disabled | 2 | the hub does not run that schedule |
| **Dashboard** | v3.2 did not design it; V4 draws a hero and a bento grid | **built** from V4 (#819): the welcome head, the bento grid, the picker, a Mesh health widget (#874) | 3 | not dragged or resized (the maintainer's decision, #819) |
| **Popovers and dialogs** | the file's dialogs | one `Dialog` and one `Modal` for every question (components first, #825) | not compared | needs screenshots |
| **Light theme** | not drawn | derived from the tokens | 4 | **no screen was compared with anything**; the maintainer decides whether it stays |

## What to do next (follow-up issues)

- [#901](https://github.com/Stellatinus/Regulus/issues/901): the side-by-side screenshots of every screen, and the class of every row marked *not compared*.
- [#902](https://github.com/Stellatinus/Regulus/issues/902): Plugins as a grid of cards, like Apps (class 1).
- [#900](https://github.com/Stellatinus/Regulus/issues/900): the name and picture in the account menu and the Accounts table (class 1, after #864).
- Class 4 rows (the position of Disks, the popups of Admin, the chips with the filter in Recent activity, the light theme, the values of the two new themes, *Physical disks* in General, the extras of the terminal and of the store) are **the maintainer's to keep or remove**; each is a question, not an issue, until he answers. *Update everything of a server* is a class 2 decision on chaining apt and Mesh.
