# Agent port: a global metrics budget, deny by default and a cap on live streams (audit issue #244)

- **Status:** decided
- **Issues:** #244
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ENG-6, SEC-1
- **Moved from:** `docs/decisions.md`, "Agent port: a global metrics budget, deny by default and a cap on live streams (audit issue #244)" (#990)

What was left over from the limits of #199:

- **A memory budget for the whole metrics store**, not only per agent: about 256 MiB, estimated from the encoded size of each report (four times the wire size plus 256 bytes, measured against the Go heap with reports of 0, 4 and 64 disks and interfaces; a test keeps the estimate within 25 % of the heap the store really holds). Over the budget, the **oldest samples of any agent** go first, so with many agents (or one that reconnects under new identities) every history gets shorter evenly instead of one agent losing everything; the newest sample of each agent is never dropped, since it is the agent's current state (one report is at most 256 KiB). Eviction costs one pass over the agents per dropped sample, the same order as the retention pass every report already makes. The number is a constant, not a setting: 256 MiB keeps a full hour for about 500 small hosts; make it a setting when someone needs more.
- **Keepalive policy**: written together with the agent's keepalive in #222 ([A dead hub connection](../../fleet/agents/0222-dead-hub-connection-keepalive-gaps-instead-replay-buffer.md)), so the two agree; the policy refuses a client that pings more often than every 15 s.
- **Deny by default for unary calls** (SEC-1): a unary interceptor checks the agent's certificate on every unary call except those listed in `openUnaryMethods` (only `Enroll`). Tested with a dummy unary service registered on the real listener: no certificate gets `Unauthenticated`, a revoked agent `PermissionDenied`, an enrolled one gets through.
- **At most 16 live streams per user** on `/api/stream`. The extra one is **refused** with 429 rather than the oldest closed (ENG-6): two windows of one user over the cap would otherwise close each other in turn for ever, each reconnecting. The dashboard opens one stream per tab and retries a refused one with its usual backoff; it does not say why (a WebSocket that fails its handshake gives the page no status code).
