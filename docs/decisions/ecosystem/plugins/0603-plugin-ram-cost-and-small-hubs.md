# Plugin RAM cost and small hubs (#603)

- **Status:** decided
- **Issues:** #603, #520
- **Date:** 2026-12-19
- **Principles:** ECO-2, ENG-6, UX-2

Measurements of `plugins/example-hello` on `linux/amd64` (2026-11-30) showed a **10.8 MB** binary and **11.1 MB RSS** resident memory beside a **36.7 MB** hub (~11 MB of RAM per plugin with a program). By contrast, a **UI-only plugin** (`components.ui` only, no program) spawns no OS process and costs **0 MB** of hub RAM.

## Decision

1. **Document the measured cost:** `docs/plugins/README.md` and `docs/plugins/writing-a-plugin.md` record the ~11 MB RSS / 10.8 MB binary cost for program plugins and 0 MB for UI-only plugins, advising authors to prefer UI-only plugins with host reads (#261, #520) whenever possible.
2. **Show per-plugin measured RAM on the Plugins page:** `GET /api/plugins` and the **Plugins** page display the measured RSS of each running plugin process (and 0 MB / no process for UI-only plugins) (`UX-2`).
3. **Warn on `small` hubs, do not block:** on a hub marked `small`, plugins with a program show a warning flag that they are not recommended on `small` hubs.
4. **Keep process isolation (`ECO-2`):** plugins continue to run in separate processes rather than a single shared supervisor process, because isolation is the reason the plugin runtime exists.

Full documentation: [`docs/plugins/README.md`](../../../plugins/README.md#footprint-and-small-hubs-603).
