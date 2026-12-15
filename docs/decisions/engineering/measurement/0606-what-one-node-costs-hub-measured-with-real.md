# What one node costs the hub: measured with real agents, over a full history (#606, 2026-11-30)

- **Status:** decided
- **Issues:** #606
- **Date:** 2026-11-30
- **Principles:** ENG-2, ARCH-8, ENG-6
- **Moved from:** `docs/decisions.md`, "What one node costs the hub: measured with real agents, over a full history (#606, 2026-11-30)" (#990)

Method, numbers and limits are in [Footprint of a node on the hub](../../../footprint.md); the script is `scripts/measure-footprint.sh`. What was decided or learned:

- **The figure to quote is the steady state, not the first minutes.** The hub keeps an hour of reports per node in memory, so a node's cost grows for the first hour and then stays flat. Measured with real agents and a 1 s report interval (so that 7 minutes hold more than a full hour at the default 10 s): **about 0.9 MiB of hub RSS per node** (0.85 with 20 nodes, 0.91 with 40). A short run at the default interval cannot resolve it: the Go heap peak left by start-up and enrollment (10 to 40 MB, handed back late by the runtime) is larger than the effect, and the first prototype even read memory going down as nodes were added. Rejected: quoting the ~0.1 MB per node that a five-minute run suggests; it understates the steady state by almost an order of magnitude.
- **RSS is read as the minimum and the median of one sample a second over a window, after a long settling**, not as one reading, for the same reason. `GOGC`/`GOMEMLIMIT` are passed through the environment so that a change of the runtime can be compared with the same script.
- **CPU is small and linear**: ~0.005 % of one core per node at the default interval for the hub (about 0.03 % at 1 s). A node adds no operating-system thread to the hub (9 to 10 threads with 0 or 40).
- **The 256 MiB `metrics_budget` stays as it is.** Its estimate (~0.5 MB of history per host for a full hour) is consistent with 0.9 MiB measured per node, history plus session plus runtime overhead.
- **Not measured, and not claimed** (ENG-2): anything on ARM or a Pi (#605), the steady state at the default interval after a full hour (the page says how to run it), more than 40 nodes (200 nodes is a linear extrapolation, about 180 MB), a connected dashboard, PostgreSQL, the SD-card write rate at steady state. Loopback and one machine: no network cost.
- **Nothing here changes a design decision**; it gives #606 and #103 ("supported minimum hardware") a measured per-node cost to work with, and the Go runtime tuning of #601 a repeatable way to be checked.
