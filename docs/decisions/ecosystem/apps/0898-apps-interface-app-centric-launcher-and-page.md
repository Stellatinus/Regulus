# The Apps interface redone: per app, a launcher and an app page (#898)

- **Status:** decided (design only: no screen is built)
- **Issues:** #898, #819, #793, #799, #797, #810, #746, #897, #906, #908, #795, #796
- **Date:** 2026-12-15 (the maintainer approved the proposal on 2026-12-14)
- **Principles:** UX-2, UX-3, UX-4, UX-5, UX-6, UX-7, ENG-3, SEC-10

After a test on a real hub (2026-12-09) the maintainer found the Apps screen poor and asked for it to be **redone, not patched**. Today one screen holds the server picker, the Docker card, two "add" buttons and a table with three buttons per app.

## What the maintainer decided (2026-12-14)

1. **The screen is app-centric:** a **launcher** of installed apps and **one page per app**. The server becomes a detail of the app, not the starting point.
2. **The runtime card is hidden when Docker is fine.** A **banner** shows only when Docker is missing or broken on a node (#795, #796).
3. **One "Add app" button** with a choice of source (the Store, a custom app #797, an automated app #810), instead of two buttons.

The other points of the proposal were approved as written.

## The design

- **The launcher** is V4's *Applications* screen ([design-system](../../../design-system.md)): one card for each installed app, with a large logo and the name, and a state mark when something needs attention. A card opens the app's page; it never starts anything by itself.
- **The app page** shows, for one app: name, logo and version; **one row per server** it runs on, each with its own state; **Open** (#893), **Settings** (#897), **Logs and health**, **Update** (#805), the power actions (**shut down red, restart amber**, as in design V4), and **Remove** (#894). What is used often is on the page; the rest is in the page's menu. Remove keeps its rule: it says exactly what is deleted and the data is kept unless the administrator chooses otherwise (UX-7).
- **Where it sits.** The launcher and the page are reached from **Services**, as today; the **Services section of the node window** (#799) lists the apps of that node and opens the same page for that node. The Store's *Installed* view keeps its grid of cards. The page of an app in the **Store** is another screen (#906, #908).
- **Adding an app** is one button; the choice of source opens the Store, the custom-app screen or the automated builder. The entries that exist keep their checks.
- **Results and errors.** A change shows what it did (never an empty notice, #895) and the list is true after it (#896): the page reads the state again after every change and says the state it found.
- **Roles (UX-3, SEC-10).** An app's actions are drawn only for a person with `apps.manage`; the hub refuses without it whatever the screen shows. An administrator sees an action that is unavailable, with the reason.
- **Components (UX-4).** Everything is built from `dashboard/src/components/`, by variants. What is missing is added to an existing component, and each addition is said in its pull request (to check against `components/README.md` when it is built): a logo tile as a variant of `Avatar`, a launcher card as a variant of `Card`, the runtime banner as a variant of `Notice`, the per-server state as `StatusBadge`, and the power actions as `Button` variants. **A log viewer has no component yet**; it is the one new component the page may need.

## What each part needs, and what is left out

| Part | Data | State |
|---|---|---|
| Name, logo, version, what it is | the installed record, and the app sheet of the index (#906) | the installed record exists; the sheet is not built |
| State per server | the apps overview the hub keeps for each node (`GET /api/apps`) | exists |
| Open, Update, Remove | built (#893, #805, #894) | exists |
| Settings | the schema of #746 and the apply path of #897 | not built |
| Logs | the container manager's `logs` operation (a closed list of the root helper) | exists in the list; no screen |
| **Health reported by the app itself** | the app API of [#731](0731-app-hub-channel-and-automatic-ntfy-setup.md) | **not built: the page shows the container's own health check and says "not reported by the app", never "healthy"** (UX-2) |
| Description, screenshots, requirements | the app sheet (#906) | **left out** until #906 exists |

## Rejected

- Keeping the server as the starting point with a better table.
- Two buttons for custom and automated apps.
- A permanent Docker card: it is information only when something is wrong.

## Implementation issues (M6, all in the pull request that records this decision)

The launcher; the app page with the per-server rows and the actions; the single *Add app* button; the runtime banner; the logs part of the page (with its component); the new strings in English and Italian, the tests and a screenshot comparison with design V4 (#901), and the `[Test]` on a real hub. #897 (Settings), #906 and #908 stay as they are and are linked from the page's issue.
