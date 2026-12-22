# Pure hub enforcement, `pure_hub_allowed`, and plugin memory limits (#1076)

- **Status:** decided
- **Issues:** #1076, #111
- **Date:** 2026-12-22
- **Principles:** NODE-1, SEC-10, ECO-1, ECO-4, ARCH-3, ARCH-4, UPD-1, UPD-4, UX-1

## What was decided

Per [0111-agent-without-hub-and-workloads-on-hubs.md](0111-agent-without-hub-and-workloads-on-hubs.md):

- **Hub-side enforcement (SEC-10, NODE-1):** Installing or starting apps, containers, or plugins without approved `pure_hub_allowed` on a pure hub is refused by the hub router (`pure_hub_workload_refused`, `pure_hub_plugin_not_allowed`), with bilingual English/Italian messages (UX-1).
- **Manifest keys (`internal/plugin/manifest.go`, `docs/plugins/manifest.md`):** `pure_hub_allowed` (boolean, default `false`) and `memory_limit` (optional systemd size, e.g. `128M`) are validated by the single validator in Regulus (ECO-1); older readers ignore unknown keys (UPD-4).
- **Administrator approval (ECO-4):** `pure_hub_allowed` is a request; on a pure hub, an administrator must explicitly approve each plugin (`POST /api/plugins/{id}/pure-hub-approval`).
- **Root helper memory limit (`plugin.set-memory-limit`):** A closed root helper operation (`ARCH-3`, `ARCH-4`) re-verifies the installed plugin declares `pure_hub_allowed`, writes `MemoryMax=<limit>` to its systemd drop-in, and applies it via `systemctl set-property`.
- **Switching `pure_hub` (`T10` via `POST /api/hub/pure-hub`):** Switching to pure is refused (`409`, `role_has_workloads`) while workloads exist on the hub, listing the blocking workloads and candidate target nodes; switching to full is always allowed.

## What is not verified

- Live cgroup `MemoryMax=` enforcement under systemd on a real Linux machine (ENG-1).
