# Automated apps: read in the hub, installed as a custom app, Store request by hand (#810 to #818, 2026-12-07)

- **Status:** decided
- **Issues:** #810, #818
- **Date:** 2026-12-07
- **Principles:** ECO-4, SEC-13, ARCH-6, ENG-1
- **Contradicts:** ARCH-9: field descriptions and flags are kept in the browser, not in the hub database (no issue in the contradictions list; #818 moves them to the hub); ARCH-6: two readers of a Compose file, the hub and `appctl import` (no issue in the contradictions list; tracked in #820)
- **Moved from:** `docs/decisions.md`, "Automated apps: read in the hub, installed as a custom app, Store request by hand (#810 to #818, 2026-12-07)" (#990)

- **The hub reads the repository** (`internal/apps/github.go`), not the dashboard: the dashboard's CSP blocks outside hosts (SEC-13). It uses GitHub's anonymous API and `raw.githubusercontent.com` (60 requests an hour); a private repository looks like "not found", so the page says only public ones work.
- **A template with placeholders, rendered on the hub** (`RenderAutomated`): values are put in as YAML nodes (so quoting is safe) and the result goes through the custom-app validator. An automated app is therefore never more permitted than a custom one (ECO-4): `build:`, host paths, the Docker socket and `container_name` are removed or refused, each with a note.
- **Build from source or take releases is open** (#815). For now a service that only has `build:` gets a required image field.
- **Field descriptions and flags live in the browser** (`localStorage`) until the hub can keep them (#818); a value that looks private is never kept.
- **The Store request is copy-and-open** (a GitHub new-issue address): no token and no account of Regulus is involved. Automating it (the person's account, or an issues-write-only token) is to be evaluated (#814).
- **Design V4** (`docs/design-system/regulus-console-v4.html`) is the reference for this page and the next ones; what it draws and is not built is #819. The two readers of a Compose file (hub and `appctl import`) are #820.
- Not verified on a real machine: the install of a generated app, and GitHub reading from a hub with real network.
