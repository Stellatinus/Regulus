# Apps: moving the runtime and app lifecycle into the unified root helper (#1009)

- **Status:** decided
- **Issues:** #1009, #60
- **Date:** 2026-12-22
- **Principles:** ARCH-3, ARCH-4, SEC-2, ECO-3, NODE-1, UPD-1, ENG-1

## What was decided

The eight fixed apps operations (`runtime.install`, `apps.refresh`, `app.install`, `app.update`, `app.start`, `app.stop`, `app.restart`, `app.remove`) are now registered on the unified Go root helper (`internal/roothelper`, `regulus root-helper`) via `internal/apps/helper_ops.go` (ARCH-3, ARCH-4).

- **Two-key workloads opt-in (SEC-2):** Hosting workloads on a node requires both the hub's grant and the node's local opt-in (`workloads: true` in `config.yaml` / `agent.yaml`, off by default per SEC-1). Both `apps.Service` (hub side, SEC-10) and the root helper (node side, ARCH-4) enforce this before running any mutating app or runtime operation.
- **Pure hub refusal (NODE-1):** A pure hub (`pure_hub: true` in `node-state.json`) never hosts workloads; both the hub and the root helper refuse mutating app/runtime operations with `apps_pure_hub_refused`.
- **Backward compatibility (UPD-1, UPD-4):** When `regulus-helper.socket` is present, `apps.Service` calls the unified root helper; on older installations before `host-sync` runs, it falls back to `request.json` (`regulus-apps.path`).

## What is not verified

- Real Docker / Compose lifecycle and `SO_PEERCRED` under systemd on a live Linux host (ENG-1).
