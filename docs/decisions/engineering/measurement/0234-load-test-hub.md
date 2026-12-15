# Load test of the hub (#234, partly done)

- **Status:** partly superseded
- **Superseded by:** [Load measurements over real connections (#370)](0370-load-measurements-over-real-connections.md), for the point "Not done"
- **Issues:** #234
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ENG-2, ENG-4
- **Moved from:** `docs/decisions.md`, "Load test of the hub (#234, partly done)" (#990)

- **A repeatable run exists** (`TestHubUnderLoad`, `docs/development.md`): N simulated agents, M polling dashboards, CPU, latency and the metrics history, with the hardware and one result written down. At 200 agents and 20 dashboards the hub used about 1.4% of one CPU at the real report rate and 4.4% at ten times it, and the two API calls answered in single-digit milliseconds at p95.
- **A finding about the measurement, not the hub:** the in-process transport (`internal/inproc`, 1 MiB buffer per direction per connection) makes memory per agent look like 2 MiB. That is the transport of the built-in agent, which only one agent uses; it says nothing about the 200 remote connections, so the test reports the hub's own estimate of the history (about 4 KiB per agent for 30 reports) and says why the heap is not the hub's share.
- **Not done, and left open on #234** (#234 was then closed in favour of #370, which measured these: [Load measurements over real connections](0370-load-measurements-over-real-connections.md)): the same run over real TLS connections, the WebSocket fan-out, the SQLite and PostgreSQL write paths under many dashboards and users, and the browser profile with 50 agents. The documents do not claim a supported scale beyond "this run" (ENG-2).
