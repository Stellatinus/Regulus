# Load measurements over real connections (#370)

- **Status:** partly done
- **Issues:** #370
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ENG-2, ENG-4
- **Moved from:** `docs/decisions.md`, "Load measurements over real connections (#370)" (#990)

`TestHubUnderRealLoad` runs the real binary as a separate hub process, so its CPU and memory are its own, with real mTLS agents, a real WebSocket per dashboard and a database write per user per second, on SQLite and PostgreSQL. The first run (docs/development.md) found nothing to fix at 200 agents and 20 dashboards: a few percent of one CPU, millisecond fan-out. It is loopback on one machine, so network latency and several machines stay unmeasured, and the browser measurement is Chromium's own metrics, not the React Profiler. No per-connection memory is claimed: the hub's start-up peak hides it (the per-node figure came later, from a different method: [What one node costs the hub](0606-what-one-node-costs-hub-measured-with-real.md)). #370 stays open for what is not measured here: the React profile and a memory snapshot of the dashboard with 50 agents, and memory per real connection.
