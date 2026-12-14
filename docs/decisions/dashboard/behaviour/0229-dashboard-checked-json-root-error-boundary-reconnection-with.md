# Dashboard: checked JSON, a root error boundary and reconnection with jitter (audit issue #229)

- **Status:** decided
- **Issues:** #229
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ENG-7, UPD-4, UX-2
- **Moved from:** `docs/decisions.md`, "Dashboard: checked JSON, a root error boundary and reconnection with jitter (audit issue #229)" (#990)

`request()` in `dashboard/src/api.ts` throws an `ApiError` with code `invalid_response` (and the HTTP status) when a 2xx answer is not JSON: by its `Content-Type`, or because it does not parse. A proxy error page or a captive portal answering 200 used to surface as a bare `SyntaxError`. The live data is checked by small guards (`dashboard/src/shapes.ts`) rather than a schema library (ENG-7): an agent needs an id, a report needs a valid time and every number the widgets read, missing or `null` disk and network lists become empty, and what fails is dropped (a stream event, a report of the history, an agent of a snapshot). The guards check what the widgets read, not the whole API. `RootBoundary` around the app (in `main.tsx`) replaces a white page with a message and a reload button; widgets keep their own boundary. The stream reconnects after a delay that doubles up to 15 s with up to half of it left out at random, so dashboards cut off together do not come back together; the delay returns to the first one only after a connection stayed open 5 s (`STABLE_MS`), so a hub that accepts and closes at once is not hammered, and after the hub's `1008 "too slow"` close the first wait is at least 5 s. Checked by tests with a fake socket and fake timers, not on a real network.
