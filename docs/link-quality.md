# Link quality between a node and the hub (#478)

The dashboard shows how good the connection between the hub and each node is: round-trip time, jitter and packet loss, measured by a small burst of echoes over the connection the agent already keeps open. It tells a person whether a slow page comes from the network or from the machine.

**Status:** design agreed by the maintainer on 2026-12-14 (comment on #478). **Nothing is built yet.** The decision is [0478-link-quality-probe](decisions/node-ops/network/0478-link-quality-probe.md). Not to be confused with *reachability* checks of a node ([node-reachability.md](node-reachability.md), #914) or with the traffic map of listeners ([network-visibility.md](network-visibility.md), #282): this page measures only the path **between one node and this hub**.

## 1. What is measured

- **Round-trip time (RTT)** from the hub to the node and back, measured by the hub's clock: average, minimum and maximum of the burst, in milliseconds.
- **Jitter:** the mean of the absolute differences between consecutive RTTs of the burst, in milliseconds.
- **Loss:** `(sent − received) / sent` as a percentage: echoes sent minus answers received in time.
- A value that was not obtained is **not measured** (`null`), never `0` (UX-2). With only one answer jitter is not measured. With no answers RTT and jitter are not measured and loss is 100 %.

The figures say nothing about the node's speed beyond the network path, and nothing about the internet path from the node: the probe goes to and from the hub only.

## 2. How a probe runs

**Phase 1 is node ↔ hub only** (maintainer). Measuring node ↔ node is deferred to the direct-links design (#1161); it needs a path between two agents that does not exist today.

- **One transport.** The probe uses the existing mutual TLS gRPC stream from the hub to the agent. No new inbound port is opened on a node (ARCH-5: the agent connects out, the hub never calls in), and UDP is not used in phase 1.
- **A burst, not a long test.** The hub sends a small batch of echoes, default **8**, **100 ms** apart, and waits up to **2 s** for each. The rate is capped: at most 10 echoes per probe and never more than 20 echoes per second to one node. The burst is small enough not to disturb the connection and short enough not to look like traffic from outside.
- **No "dummy app" or synthetic benchmark through the store.** Those are not part of the standard probe (maintainer). If a longer benchmark is ever offered, it is a separate, explicit action, never automatic.
- **When it runs:**
  - **Scheduled**, at a low frequency: every **5 minutes** per connected node, staggered so that all nodes do not answer at the same second.
  - **On demand**: **Measure now** in the node window. On-demand probes are limited to one per node each **30 s**.
- **One probe per node at a time.** If a probe is already running, a new request is refused with `probe_running`; the scheduler skips that node. Across the fleet the hub runs only a few probes at once (cap) so a large fleet never produces a burst of load, and a probe of the hub's own server is allowed and measured like any other.
- **An offline or disabled node is not probed.** Its last stored result stays visible with its age and the state *offline* / *stale*; nothing is invented (UX-2).
- **Echoes travel as hub commands.** The wire protocol changes add-only ([versioning.md](versioning.md)): a new command kind (the next free number in the `Command` oneof; numbers already reserved stay reserved), an echo reply carrying the hub's send timestamp, and a capability flag that the agent reports in a new field of `Heartbeat` (the next free field). An older hub ignores the new field and never sends the new command; an older agent answers `unsupported` and the hub shows `agent_too_old` for that node instead of a failure. Golden protocol tests cover both directions, and the update contract messages keep their meaning (UPD-2).

## 3. Storage, retention and the API

- **Storage:** each probe result is one row in the hub's shared database (SQLite and PostgreSQL, with a migration for both; NODE-6), so the result survives a hub restart and a failover. Fields: node id, time, trigger (`scheduled` or `on_demand`), sent, received, RTT average/min/max, jitter, loss, and the actor for an on-demand probe.
- **Retention:** 7 days, and at most 2,000 rows per node, whichever comes first. The newest row is always kept. Retention runs on the hub's timer, not in a browser.
- **API** (design; the final paths are set by the implementation issue, behind the existing session or a scoped token, SEC-10):

  | Method and path | What it does | Who |
  |---|---|---|
  | `GET /api/agents/{id}/link-quality` | the latest result, its age, whether it is stale, and the recent results for the card | permission **`servers.ping`** |
  | `POST /api/agents/{id}/link-quality/probe` | starts one on-demand probe; answers `202` and the result arrives on the live stream; errors: `offline`, `agent_too_old`, `probe_running`, `probe_rate_limited` | permission **`servers.ping`** |

- **Permission `servers.ping`** is new in the closed list (`internal/auth/permissions.go`), given by default to `admin` and `operator`; a viewer does not receive it (UX-3) and may be given it in a custom role. It needs **no step-up**: it changes nothing on the node and reveals nothing secret. An API token needs the permission like a session.
- **Audit:** an **on-demand** probe writes one entry, `node_link_probe` (who, node, trigger; no addresses or values), because a person caused traffic on a server. Scheduled probes are written to the hub's log only, at a low level, and are not audit events.

## 4. Dashboard

- **Where:** a **Link quality** card in the node window's General (node window, [design-system.md](design-system.md)), beside the system cards; it is drawn only for a person holding `servers.ping`.
- **What it shows:** average RTT, jitter and loss with their time; a state word (not measured, measuring, offline, stale); and a **Measure now** button (disabled while a probe runs or a node is offline, with the reason in its tooltip).
- **States:** a node that never answered shows *not measured* with the reason; a fresh result older than **15 minutes** (three missed scheduled probes) is shown as *stale* with its age; an offline node keeps the last result with its age and *offline*.
- **Thresholds** (a starting point, part of the rule that the implementation can make configurable):

  | Verdict | When |
  |---|---|
  | **good** | loss < 1 %, RTT < 50 ms, jitter < 20 ms |
  | **warning** | anything between good and bad |
  | **bad** | loss ≥ 5 %, or RTT ≥ 150 ms, or jitter ≥ 50 ms |
  | **unknown** | no fresh result (not measured, offline, stale) |

- **On the traffic map / node summary line:** the connection between the hub and a node is drawn in the colour of the verdict (good, warning, bad, unknown), using the design system's status tokens, never colour alone: a legend, a text label and an accessible name carry the same information (UX-6). The line is not drawn if the map's data does not include the node; it is never guessed.

## 5. Alert `node_link_degraded`

Defined with the other alert conditions in [alerts.md](alerts.md): **off by default**. When turned on for a rule, it opens after **3 consecutive scheduled probes** are *bad* and resolves after **2 consecutive scheduled probes** are *good*. On-demand probes never open or resolve it (a person testing the link does not create alerts). It reads the stored probe results; an offline node raises only `agent_offline` and this alert resolves when probes resume and are good. It is about the node's path to the hub, not about the internet.

## 6. Out of scope of this design

- Node ↔ node latency and loss (direct links, #1161).
- Internet reachability or speed tests; DNS, HTTP or port checks. A node's listeners and traffic map are [network-visibility.md](network-visibility.md).
- Long benchmarks and synthetic load through the app store (a separate idea, not approved, not in the standard probe).
- Quality of the hub's own uplink beyond each node's own path.

## Implementation issues (proposed, milestone M4)

The maintainer asked to record the design and proceed with implementation issues. Each issue is one PR and names the principles it applies; each carries a **Done when** line with what can be checked:

1. **Protocol and probe execution** — add-only echo command/reply and the `Heartbeat` capability; hub sends the burst, computes RTT, jitter and loss; bounds (8 echoes, 100 ms apart, 2 s timeout, caps, one per node); old agent → `agent_too_old`; update-only session refuses the command; golden protocol tests. **Done when:** a real hub and a real node measure 8 echoes with the bounds shown in the log and tests, an agent of the previous release reports `agent_too_old`, and the protocol golden files show the new fields add-only.
2. **Storage, scheduler and retention** — table on SQLite and PostgreSQL with migration, 7-day / 2,000-row retention, 5-minute staggered schedule, latest row after restart, failover keeps history. **Done when:** a hub updated from the previous release has the table after start; a restart keeps the last result; rows older than 7 days or beyond 2,000 per node are removed while the newest stays.
3. **API, permission and audit** — `servers.ping` in the closed list with defaults, `GET`/`POST` endpoints, error codes, on-demand audit `node_link_probe`, scheduled not audited, live event with the result. **Done when:** an operator measures on demand and sees `node_link_probe` in Recent activity, a viewer is refused, an API token without `servers.ping` is refused, a second probe within 30 s answers `probe_rate_limited`, and an offline node answers `offline`.
4. **Dashboard card and map line** — Link quality card with states, **Measure now**, thresholds, stale after 15 minutes, map line with status tokens, legend and accessible label; English and Italian; keyboard and 390 px. **Done when:** the card and the map line show the same verdict in dark and light, the states are reachable on a real node, and the look is checked in both languages.
5. **Alert `node_link_degraded`** — rule, off by default, opens after 3 bad scheduled probes, resolves after 2 good, ignores on-demand results, tests with a fake clock. **Done when:** with the rule on, a node on a throttled link opens the alert after three scheduled probes and resolves after two good ones, and an on-demand probe changes nothing.
6. **`[Test]` on a real hub and a real node** — the full flow on two real machines (or a VM), with a throttled link if available, recorded in [verified-systems.md](verified-systems.md). **Done when:** the Advanced and Complete lines named for #478 are run and their results written there.

Everything above is design. Nothing was run (ENG-1).
