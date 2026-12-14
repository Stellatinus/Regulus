# The dashboard exported as one HTML file with a fake hub

- **Status:** decided
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-12-07 (first in git history)
- **Principles:** to be filled in by #1002
- **Moved from:** `docs/decisions.md`, "The dashboard exported as one HTML file with a fake hub" (#990)

Someone who wants to improve the interface (a designer, an AI tool) should not need the whole repository, a hub and agents. `make dashboard-html` builds the unchanged dashboard sources with a mock of `fetch` and `WebSocket` and inlines everything into one file. We chose a mock in the page over running a real hub with fake agents (needs Go, ports and a database, and is not a single file) and over a static screenshot or HTML dump (not interactive, no live data, loses the React behaviour). The cost: the mock must be kept in step with the API the pages read; a missing endpoint shows up as a 404 and a `[demo]` console line, not as a build failure. Not verified: pages behind plugins, the store, the terminal and the file editor show empty or inert data.
