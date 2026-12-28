# Notification panel (design)

**Status: design for #533, proposed, waiting for the maintainer's agreement. Nothing here is built, and no code is written until it is agreed** ([AGENTS.md](../AGENTS.md): a new area starts with a design). The bell is **not in design v3.2** ([design-system.md](design-system.md)); this page starts from the issue.

**The idea (#533).** A **bell** to the left of the account menu in the notch opens a **panel**: one place for what needs an administrator's attention, with an unread count on the bell.

## What exists today, and what does not

| Thing to show | Where the data is today | State |
|---|---|---|
| A new release of the core (hub and agents) | the update state of the hub (`core.update`, the Updates page) | exists |
| A plugin install, update or removal finished, failed | the store's progress record (#530), kept **in memory for a minute** | exists, not kept |
| A plugin update is available | `GET /api/store` (`latest` against `installed`) | exists |
| A server went offline, a disk is full, a certificate ends | the alert rules of [alerts.md](alerts.md): the evaluator runs on the hub (#404); the dashboard list and badge, the API and delivery are **not built** | half |
| A failed backup | [backup.md](backup.md) is a design | no data yet |
| A message from an installed app or plugin | no door exists; it needs the host side of plugins (#261, #287, #288) | not designed |
| Other system events | the audit log has events, but it is a log, not a list of things to act on | exists as a log |

The panel must not invent a source that does not exist: what is "no data yet" does not appear until its feature does.

## One decision first: a view, plus one table

Two kinds of item behave differently, and the design follows that:

- **State-based:** true until the cause is gone: *a core update is available*, *a plugin update is available*, *an alert is open*. Copying them into a table would let the panel disagree with its source (an update installed, a notification still there). So they are **not stored**: the hub **derives them when the panel is read**, from the source of truth, and they disappear when the cause does. A user can still mark one **read** (and, if it is dismissible, hide it until it changes: a newer release is a new item).
- **Events:** one-off, true once: *plugin X was installed*, *X failed and was rolled back*, *a backup failed*, and every message an app or plugin sends. These are **rows in a table** with a retention.

The panel is the two merged and sorted by time, newest first, unread first within a level.

## Data model (proposal)

A notification, in the API and in the table for events:

| Field | Meaning |
|---|---|
| `id` | stable; for a derived one built from its source (`update:core:1.2.0`, `alert:<id>`, `update:plugin:disks:0.2.0`) so a read mark survives reads |
| `source` | `core`, `plugin:<id>` or `app:<id>` |
| `level` | `info`, `warning` or `error` |
| `title`, `text` | English and Italian (`{en, it}`); core items come from the dashboard's catalogs by `code` and `args` (as the audit log's details, #368), so a text follows the language of the page; a plugin or app gives both texts |
| `link` | a route inside Regulus (`#/plugins/store`, `#/settings/updates`, an alert); nothing else unless the manifest declares the host |
| `created_at` | when it began |
| `requires` | the permission that lets someone see it (below) |
| `dismissible` | an event can be cleared; a state-based item goes by itself |

**Where it is stored.** The table of events, `notifications`, in the hub's database (both SQLite and PostgreSQL, expand-only migration, [updates.md](updates.md#rollback-and-the-schema-range)); **read marks per user** in `notification_reads(user, id, read_at)` and **dismissals per user** in the same way, so one administrator clearing an item does not hide it from another. **Retention:** events for 30 days, and at most 500 per source (the oldest go first); a plugin that floods loses its own oldest, not others'. These numbers are proposals.

## Delivery

- **To the dashboard:** the live stream already carries `plugins.changed`; add `notifications.changed` (no payload: the page reads the count and, when the panel is open, the list again), as the Plugins page does. The unread count on the bell comes from `GET /api/notifications?summary=1`. No polling.
- **Relation to #414 (email and webhooks):** one event source, several channels. [alerts.md](alerts.md) already names the dashboard as the channel that is always on; **the panel is that channel**. An alert opening writes one event for the channels it is configured for (email, webhook) and shows in the panel from the same state; the panel adds nothing to what a channel receives. The word *notification* in alerts.md means a message to a channel; in the panel it means an item. The glossary says both (below).
- **Alerts:** the bell takes the place of "a badge in the header" in alerts.md; the Alerts page stays the full list with acknowledge, and the panel links to it.

## Who sees what

Each item carries the permission needed to see it, and the panel lists **only what the viewer holds**: core updates need `core.update`; plugin operations and plugin updates need `plugins.manage`; alerts need `servers.read`; app and plugin messages need the permission their manifest names, and no more than the viewer's own. A role with nothing to see gets a bell with no count (and no panel). What an app or plugin may send is limited by the host, never by the sender: **a rate limit** (proposal: 20 per hour per source), **a size limit** (title 80 characters, text 400), **no HTML or markup** (text only), **no link outside Regulus** unless the manifest declares it and an administrator approved the plugin, and **a level cap** (`error` only for sources with a manifest key that asks for it). A source that breaks a limit is dropped and the drop is counted in the audit log.

## Behaviour

- **Mark as read** one, or **mark all**; opening the panel does not mark anything.
- **Filter** by source and by level; **clear** the dismissible ones (events) for the viewer.
- Items that **stay until the cause is gone** (an update available, an open alert) show a **Resolve in** link instead of a clear button, and cannot be cleared.
- The bell shows the unread count (`9+` above nine); an `error` unread turns it to the warning colour.

## Accessibility

The bell is a button with an accessible name that includes the count (*Notifications, 3 unread*), the count is in a **polite live region** (announced when it grows, not on every read), the panel is a labelled popover that opens and closes with the keyboard (Escape returns the focus to the bell), every item is reachable by Tab, and the unread state is **not** colour alone. It works in every theme and at a phone width (the panel becomes a full-width sheet).

## The plugin and app side

A manifest key (proposal: `notifications: {permission, max_per_hour}`) and an SDK call, behind the permissioned door of the plugin host. It depends on #287 and #288 and on the host side of plugins (#261), none of which exists, so **it comes last** and nothing about it is promised before they are designed.

## Build order, once agreed

1. **The core panel and the bell**: the endpoint, the stream event, the read marks, with the two state-based sources that exist today (core update, plugin update) and the plugin operations (which need the store's progress record kept, #530).
2. **Alerts in the panel**, when the alert API of [alerts.md](alerts.md) exists.
3. **Apps and plugins**, after #287 and #288.

Each is its own issue with a "Done when" line; the permissions, the audit events and the strings (English and Italian) are part of each, and the lines for [verified-systems.md](verified-systems.md) too.

## The relay and ntfy (#724, direction of 2026-12-04)

**Status: direction given by the maintainer; the first step (a push channel) is built, the rest is not.**

**What was decided.**

1. **Regulus relays notifications; nobody else needs ntfy.** The hub (later also the access gateway, #161) holds the channels and the tokens. A node or an app that wants to notify does not install ntfy and never holds a token: it asks the hub, which checks who it is, the permission, the rate and the size, and publishes (the "publishing door", #729; for a plugin it is part of the host side, #261). The maintainer's example is an app such as Radarr asking for its messages on a channel of its own.
2. **Private by construction.** No public topic and no word anybody can guess: a topic is 16 to 64 characters, made by the hub when none is given, stored sealed like a password, shown once and carried in the body of the request, never in an address. The access token is a secret as well. A message carries no secret (the rule of #112 and #157) and a channel can be **minimal**.
3. **The first test uses the ordinary ntfy app** on the phone, subscribed to the topic. **The text is then readable by the ntfy server**, so the first version is meant for a server the administrator runs (https, with access control). **End-to-end encryption needs our own app** (the standard app would show only ciphertext): the app, which holds a key shared with the hub, comes with Regulus Access (#152, #159), and the same channel then sends a sealed payload and a generic notification text. The key exchange is part of #157 and is not designed here.
4. **Where the code lives (#718, #1232).** By the maintainer's decision of 2026-12-14 ([1047-ntfy-moved-to-notify-channel-plugin.md](decisions/monitoring/alerts/1047-ntfy-moved-to-notify-channel-plugin.md), `ECO-8`), the built-in `ntfy` kind has been removed from `internal/notify` and the core channels API, and replaced by the `notify.channel@1` plugin contract (`PluginNotifyChannelService`, [0718](decisions/monitoring/alerts/0718-plugin-notify-channel-api.md)) implemented by the `ntfy` plugin (Stellatinus/Regulus-Plugins#77). Existing `kind = 'ntfy'` channels in `notify_channels` are preserved and migrated on read (`UPD-1`, `UPD-6`).
5. **ntfy on iOS and from a self-hosted server.** Not verified: instant delivery to an iPhone may need the upstream relay of ntfy.sh (the message is then only a wake-up with a message id); the test on a real phone (#728) decides.

**Built (2026-12-04, pending move to plugin in #1047 / #1232):** the `ntfy` kind of channel (#725), its API and the audit (#726, an extension of the channels API of #650), and **Settings, Notifications** (#727): list, test, turn on or off, delete, and add an ntfy channel, with the topic shown once in a dialog. Making an email or webhook channel from that page is not built (the API has them). **Adding an ntfy channel (2026-12-04)** starts with a choice. **Custom** is the form with every field (server, topic, token, language, minimal). **Automatic** (pick the ntfy container, give a name and a language, Regulus fills in the rest) is shown but off: it needs the way the hub talks to apps, **designed and approved on 2026-12-14 in #731** ([decision](decisions/ecosystem/apps/0731-app-hub-channel-and-automatic-ntfy-setup.md)): the hub lists the ntfy containers read-only through the root helper, the administrator picks one and gives a name and a language, and the hub makes the access token in a controlled step. Not built; #1047 / #1232 move the ntfy channel into a plugin first. The server must be **https**; an **http** address is accepted only after a second step, a dialog that asks to type the word `http` again, and the API refuses it without `allow_http: true`. http is never suggested and never one click, because the secret topic and the token would cross the network in clear text. **The publishing door (#729)** is built on the hub side only ([below](#the-notification-relay-729)). **Not built:** the app, sealed payloads. Not verified in a real browser or on a real phone (#728).

### The notification relay (#729)

The hub takes a notification from an app (`POST /api/app/v1/notifications`, [apps](apps.md#the-app-api-of-the-hub-1103)) or from a node (`AgentService.PublishNotification`, identified by its mTLS certificate) and delivers it, so that neither holds a channel token.

- **Off by default (SEC-1).** It goes only to the channels that are on and take the event `relay` (*Apps and nodes* in the ntfy form, or `events` in the API). With none, the caller is told so (`no_channel`), never "accepted".
- **Bounds (ENG-6).** 20 messages a minute per source, 16 KiB of input, title cut at 200 bytes, body at 2 KiB, category at 64 bytes; a severity that is not `warning` or `critical` is `info`. Relayed messages use at most half of the delivery queue, so they never crowd out alerts.
- **Drops** are counted in the hub's memory and audited as `notify_relay_dropped` (the source, the reason and how many; never the content), at most once a minute per source and reason. `alert_delivery_failed` of a relayed message is likewise at most once a minute per channel (SEC-12).
- **Not built:** a stored list of channels per source (today a `relay` channel takes every source), and a permission per source; no app can call the door yet (no token is issued) and no agent sends from a node. **Not verified** on a real system.


## Open questions for the maintainer

1. **View plus table** as above, or one table for everything (simpler, but it can disagree with its source)?
2. **Per-user read and dismissal** as proposed, or shared for the whole hub?
3. **Retention:** 30 days and 500 per source?
4. Is a core-update notification shown to everyone with `core.update`, or only to administrators?
5. **The bell for roles with nothing to see:** hidden, or shown empty?
