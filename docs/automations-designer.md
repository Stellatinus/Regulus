# Automation designer

**Status: the editor is built and locked (alpha). The hub has the version 1 model, its validator and an API that stores drafts (#1167); the hub runs enabled automations (#1168, not run on a real machine); the editor on that API is design (#476, #803).** This page is the design that [#476](https://github.com/Stellatinus/Regulus/issues/476) asks for: the model the editor writes, the first version's triggers, conditions and actions, what needs a password check, how an alert becomes a trigger, the dry run, the history of runs and the audit entry of each run. The choices and their principles are in [the decision](decisions/ecosystem/automations/0476-automation-designer.md). The look follows the maintainer's file, `design-system/regulus-console-v4.html` ([how it was matched](#the-look-matched-to-the-file)).

## What exists today, and what does not

| | |
|---|---|
| **Exists** | The list and the visual editor in the dashboard (`dashboard/src/AutomationsPage.tsx`, `dashboard/src/automations/`, the pieces in `dashboard/src/components/Flow.tsx`), behind the *Automations* switch of Settings (off by default). They write a **draft** of the version 1 definition below and keep it **in this browser** (`localStorage`, key `regulus.automations.v1`). A **dry run** in the browser simulates the trigger, the condition and the requirements from the list of nodes the dashboard already has, and prints the plan. On the hub (#1167): the model and the validator in Go (`internal/automation`), `regulus automation check <file>`, drafts stored in the hub database and replicated, [their API](http-api.md#automations-1167), the permissions `automations.read` and `automations.manage`, and the audit events `automation_saved` and `automation_deleted`. |
| **Does not exist** | The runtime (nothing watches a trigger, nothing acts), the editor using the hub's API, enabling and its step-up, the hub's dry run, the history of runs, the audit events of enabling and running, and the check of an owner's permissions at run time. |

So, by UX-2 and UX-3: the page carries an **Alpha: drafts only** label and a notice on every screen, a draft **cannot be switched on** (the switch is drawn, disabled, with its reason), the "Last run" of a card says *none, nothing runs yet*, and the dry run says it is a simulation that executes, starts, stops and sends nothing. Nothing in the dashboard says or implies that an automation ran.

## Who runs an automation

**The hub.** The hub already holds what a trigger needs and what an action needs: the alerts and their state ([alerts.md](alerts.md)), the registry of nodes, the jobs (update rollouts, package updates, backups), the audit log, step-up, and the roles. It is also where state survives a failover (NODE-6). Rejected: an **agent** (it would need a copy of the rules and the state, and a node reports facts, it does not decide: NODE-3), and a **plugin** (a plugin runs sandboxed on a hub with no root and only through the host API: ECO-2; an automation would need a host API as wide as the core's own). The logic and the runtime are in this repository; [Regulus-Automations](https://github.com/Stellatinus/Regulus-Automations) is only the store of packages that declare what they touch (ECO-1, #803).

An action is **never a command**. It names an operation the core already has, with fixed arguments, and the hub does it the way it does it when a person asks: the same permission check, the same closed operation on the node (ARCH-4), the same audit event. An automation cannot do what its owner cannot (SEC-5), and a package from the store gets nothing the administrator has not approved (ECO-4).

## The model, version 1

A definition is data with a `version`. JSON is the form the editor writes; the store's `automation.yaml` carries the same keys. A reader ignores a key it does not know and a value it does not know is shown as it is (UPD-4); `version` goes up only when a meaning changes.

```json
{
  "version": 1,
  "id": "auto-nightly-index",
  "name": "Index the downloads when a download finishes",
  "enabled": false,
  "node": "all",
  "trigger": { "kind": "event.job_finished", "param": "any" },
  "condition": { "kind": "time_window", "from": "08:00", "to": "22:00" },
  "requires": [
    { "node": "node-b", "kind": "app", "name": "file-indexer", "whenOff": "keep" }
  ],
  "actions": [
    { "kind": "app.start", "node": "node-b", "name": "file-indexer", "detail": "" },
    { "kind": "notify", "node": "", "name": "", "detail": "Index built" }
  ]
}
```

| Key | Meaning |
|---|---|
| `id`, `name` | the identifier (1 to 64 of `a-z`, `0-9`, `-`, `_`) and the administrator's name (80 characters) |
| `enabled` | **always `false` in a draft**: the editor cannot enable; enabling is a separate act that needs the password check (below) |
| `node` | the nodes the trigger and the condition look at: `all` or an agent id (the hub's own server is `local`) |
| `trigger` | one trigger: `kind` and one `param` (see the table) |
| `condition` | none (`always`) or one condition (see the list); an array of conditions is a later, add-only extension |
| `requires` | the things the automation needs to be on, **on which node**: `kind` is `app`, `container`, `service` or `plugin`; `whenOff` is the policy of #803, `start` when omitted |
| `actions` | an ordered list of the actions below; each has a `kind`, a `node` where it needs one, a `name` where it needs an app, and a free `detail` (the text of a message). **Never a secret and never a command** (SEC-6, ARCH-4). |

**Bounds** (ENG-6): at most 256 automations, 32 requirements and 32 actions each; 64 bytes for a node, 128 for the name of a required thing or an app, 1024 for a `detail`; a definition is at most 64 KiB, as sent and as stored.

### Triggers of version 1 (the maintainer's decision of 2026-12-14)

| Family | `kind` | `param` |
|---|---|---|
| **Scheduling** | `schedule.cron` | a five-field cron expression (`0 3 * * *`): minute 0-59, hour 0-23, day 1-31, month 1-12, weekday 0-7; each a list (`,`) of `*`, a number or an ascending range (`1-5`), with `/step` after `*` or a range; no names, no macros |
| | `schedule.daily` | a time `HH:MM` in the hub's local time |
| **Regulus alerts** | `alert.opened`, `alert.resolved` | an alert condition of [alerts.md](alerts.md) (`agent_offline`, `disk_full`, `memory_high`, `cpu_high`, `certificate_ending`, `update_failed`, `hub_lock_lost`, `units_behind`: the list of `internal/alerts`) or `any` |
| **System events** | `event.app_update_available` | none |
| | `event.job_finished` | a kind of job (`rollout`, `apt`, `backup`) or `any` |

**Not in version 1:** thresholds on raw metrics. What the core offers for "CPU above 95% for 30 minutes" is the **alert** `cpu_high` (a rule with a threshold and a duration, quiet by default), and an automation triggers on that alert, so the threshold lives in one place (ARCH-7). The time window of "Scheduling (cron / time windows)" is the condition `time_window`, which can narrow any trigger, plus `schedule.cron` for a window written as cron.

### An alert is a trigger

An automation does not re-evaluate anything an alert already evaluates. `alert.opened` and `alert.resolved` fire on the **change of state** the alert machine records (one per opening and one per resolution, after its duration and recovery time, so a flapping condition cannot start a storm), and an acknowledged alert starts nothing more. The alert's channels (email, webhook, ntfy) are unchanged: an automation is a second consumer of the same event, never a replacement of the channels, and an automation's own notification goes through the channels that take a new kind of event, `automations` (add-only, like `alerts`, `failover` and `access`, see alerts.md "Shared delivery code").

### Conditions of version 1

`always`, `hubs_only` (the target has a hub), `node_online` (the target node is connected when the trigger fires), `time_window` (`from` and `to`, local time of the hub, crossing midnight allowed). A condition is checked when the trigger fires; a false condition ends the run quietly, with a line in the history.

### Requirements and the policy when a thing is off (#803)

Each requirement names a node, a kind (`app`, `container`, `service`, `plugin`) and a name, and says what to do if it is off:

| `whenOff` | Behaviour |
|---|---|
| `start` (default) | start it and **leave it running** |
| `keep` | start it for the run and **stop it again** after the last step; if it was already on, leave it on |
| `fail` | do not start it: **fail the run** with a clear message |

The check is made **when the automation is enabled** and **again each time it runs**. Where the remembered previous state of a `keep` is stored (so that a hub restart in the middle of a run does not leave something running), what happens when the restore fails, and how data moves between nodes are **open** in #803 and in the implementation issues below; the answer must keep the state in the shared database (NODE-6) and the move must be a closed, audited operation with its own permission and step-up. The dashboard cannot yet see whether an app or a service is on, so its dry run says **not reported** for that fact and shows what the policy would do.

### Actions of version 1

| `kind` | What it does | Permission its owner must hold | Notes |
|---|---|---|---|
| `notify` | a message through the notification channels that take `automations` events | none beyond enabling | `detail` is the text; it is never written to the audit log (SEC-12) |
| `node.updates` | applies the package updates on a node (the apt card's operation) | `core.update` | the node's own limits and the helper's checks apply (ARCH-3, ARCH-4) |
| `app.start`, `app.stop` | starts or stops an app on a node | `apps.manage` | the apps manager's rules apply (ECO-3, ECO-5) |

**Deliberately not offered:** a restart or shut down of a machine and a distribution upgrade (Regulus never reboots or upgrades a distribution on its own: UPD-8; `servers.power` stays a person's act), any command typed by a person (ARCH-4), changes to users, roles, tokens or exposure (SEC-4), and anything in a place Regulus did not create (ECO-5). An action is added only by a change of the core that names its permission and its place in this table.

## Password check, permissions and approval

How the hub does it today (#1168):

- **Enabling** checks that the person holds every permission the actions need, that the account that saved the automation (its **owner**, whose rights each run uses) exists and is enabled, and, when the request names the `updated_at` looked at, that nothing was saved since.
- A run whose owner is gone or disabled is **refused** (`owner_unavailable`), `notify` included.
- **Requirements** (#1169): an `app` requirement needs `apps.manage`, at enable and of the owner at each run, and nothing is started unless all are allowed. An app that is `partial` or `unhealthy` is neither off nor stopped by `keep`: the step fails (`requirement_degraded`). A pure hub refuses to start an app on itself.
- **Restoring `keep`:** the state is stored before the start and forgotten only when the stop worked, or the start surely never happened. A failed stop is audited once (`automation_keep_restore_failed`), opens the alert `automation_restore_failed`, and is tried again, later each time, up to every hour. A server removed from Regulus is given up (`automation_keep_restore_abandoned`).
- **`event.app_update_available` has no source yet** (the hub computes available app updates only when the Apps page is read), so it can be saved and not enabled (`trigger_not_available`).
- **`event.job_finished`** fires when a package run (`apt`), a rollout or a kept backup (`backup`) ends. A package run that an automation started fires nothing, so an automation cannot feed itself.
- **`node.updates`** is one package run for all its servers, with the checks of a run by hand: lists older than one hour fail the step (`apt_lists_stale`; automations do not refresh them). The step says `updates_started`: the run goes on after the automation's, and its end is in the audit log.
- Triggers only **queue** a run; one worker executes them in order, and a run disabled or saved again while it waited is skipped (`automation_changed`). At most 64 wait; over that the firing is refused (`queue_full`). Runs still queued when the hub stops are not executed and leave no record.


- **Enabling an automation, and every modification of an enabled one, needs a recent proof of the password (step-up)**, and never passes with an API token (SEC-4, SEC-5; maintainer, 2026-12-14). Reading a list and running a dry run do not.
- **Every action** also needs the permission of the same action done by hand, held by the automation's **owner** at the time of each run (SEC-5): an owner who loses a permission makes its automations fail at that step, they do not keep working with the old right.
- An automation (one made here, or one from the store) **declares what it touches** and an administrator approves it when enabling it (ECO-4); an automation from the store passes the same validator as one made here and is never more permitted (ECO-1, ECO-4).
- **The server decides** (SEC-10): the editor hiding or locking something is a help, the hub refuses on its own. Who sees the section: it is shown to those who hold `settings.view` and have switched the feature on; a viewer does not see it (UX-3).

## Dry run (the maintainer's decision of 2026-12-14)

A dry run **simulates the evaluation of the trigger and the condition, verifies `requires`, and prints the plan of the actions without executing**. It starts nothing, stops nothing, sends nothing, changes nothing on a node and writes no audit entry of a run (it did nothing). It is offered on a draft and on an enabled automation, with the permission to see automations.

- **Today (browser):** the page does it from what it has (the list of nodes, the clock) and says so. For anything it cannot see (the state of an app, a service, a container) it prints **not reported**, never *ok* (UX-2). The result is a list of **checks** (each with a word, never colour alone: *ok*, *check*, *fails*, *not reported*) and the **plan**, in order, including the start of a required thing and the stop that `keep` adds at the end.
- **With the runtime (not built):** the same report from the hub (`POST /api/automations/{id}/dry-run`), which knows what is really on, and the dashboard stops simulating.

## History of runs and the audit entry of each run

- **A run** is the record of one firing: the automation and the version of its definition, what fired it (`schedule`, `alert` with its id, `event`), when it started and ended, the outcome (`ok`, `failed`, `skipped` by a condition, `refused` by a missing permission) and one line per step with a result code. It never holds the content of a message or of an output. History is **bounded** (for example the last 200 runs of an automation and 90 days: ENG-6), and the cut is said where it is shown.
- **Audit:** `automation_saved`, `automation_enabled`, `automation_disabled`, `automation_deleted` (who, which automation, the **names** of the fields changed), and `automation_run` for **every execution**, with the trigger, the actions done and the outcome, as the owner (SEC-4, SEC-12). A refused run is audited too.
- The list shows the **last run** from this record; until the runtime exists it says *none, nothing runs yet*.

## What the editor shows when

A person who may use it always sees the whole editor, the locked switch included, with the reason (UX-3). The page tells what a real run will need in the panel **When it can run**: the status (*a draft: it cannot be enabled yet*), the password check, the audit, and the permissions its actions need (computed from the actions chosen).

## The look matched to the file

The list and the editor are made of components from `dashboard/src/components/`, in V4's own measures: `FlowCard`, `FlowStrip`, `FlowChip`, `FlowCanvas`, `FlowNode`, `FlowConnector`, `EditorShell`, `EditorPanel`, `EditorBar`, `StepCard`, and variants of existing ones (`PageHeader look="v4"`, `Switch tone="ok"`, `StatusBadge variant="soft"`, `Button variant="action-danger"`, `EmptyState title`). Colours come only from the theme tokens, so Regulus Dark, Obsidian OLED, Slate, light and system follow; the V4 hues that already had a token use it (amber, violet, rose, green inks, `--chart-amber`, `--accent-mesh`, `--chart-ram`, `--ok`), and the one colour with none, the dotted board of the flow canvas, got two tokens with a value per theme: `--canvas` and `--canvas-dot` ([design-system.md](design-system.md), "Colours outside the base tokens").

What differs from the file, and why:

| Difference | Why |
|---|---|
| A notice on every screen and an *Alpha: drafts only* tag; "Last run" says none; the switch is locked; the "Esegui Test" button is a *Dry run* that executes nothing | UX-2, UX-3: the file's mock runs things, the dashboard cannot |
| The source badge of a card says *Draft* (the file: *Store* or *Personalizzata*) and the last-run line is `--faint` where the file's `--text-muted` is dimmer | no store yet; `--faint` is the lightened grey that passes 4.5:1 (#571, UX-6) |
| Extra panels: requirements (with policy), a dry run, *When it can run*; trigger families as groups; the trigger's parameter fields | the maintainer's decision of 2026-12-14 and #803 add them; the file has none |
| The file's step cards have no labels; here each field has an accessible name (`aria-label`) and no visible label, so the look is the file's | UX-6 |
| The select arrow is the dashboard's own, drawn in the token colour; the file uses the browser's | the dashboard's one form look (#848) |
| `.section-header` of the file centres the head's actions and sets a 20 px title; the dashboard's other pages keep their older head (22 px, actions at the top) | an existing component is not restyled for one page: `PageHeader look="v4"` is the file's, and a decision is needed on making it the default for every page |
| The buttons are the dashboard's `action-btn` and `primary-cta-btn` (alpha .07 / .08 where the file has .05 / .09 on the plain button) | existing components, not touched |

## Not verified

- The look was compared with the file in a browser (Chromium, headless) at 1440 px and 390 px in the four dark and light looks, and the computed measures (size, padding, radius, colour) of the matching elements were compared by script (the report is in the pull request). **No person has looked at it, no real device or screen reader has been used**: a standalone `[Test]` issue is opened after the development issue is closed, never together with it. What it will ask: look at the page beside `docs/design-system/regulus-console-v4.html` at 1440 px and 390 px in the four looks; make, edit, simulate and delete a draft; use it by keyboard, with a screen reader and with reduced motion; switch to Italian.
- Nothing here ran against a hub with the runtime, because there is none. The model, the audit events, the history and the hub dry run are design.

## Implementation issues

Opened from this page (see the pull request for the list): the model and its validator in Go (with #839, #1056), the hub store and API with the permission, the runtime (triggers, requirements and policies, state), the step-up on enable and the audit, the `automations` event kind for channels, the dashboard on the hub's API (unlock, run history, the hub's dry run), and the real-browser check of the editor. #840 (steps that wait, notifications), #689 (an automation requires a plugin and a plugin suggests an automation), #799 (the node window lists the automations that touch a node) and #841 (the verification lines once an engine exists) stay where they are.
