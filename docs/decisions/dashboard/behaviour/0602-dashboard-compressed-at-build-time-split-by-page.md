# The dashboard is compressed at build time and split by page (#602)

- **Status:** decided
- **Issues:** #602
- **Date:** 2026-12-01 (first in git history)
- **Principles:** ARCH-8, ARCH-1, SEC-11
- **Moved from:** `docs/decisions.md`, "The dashboard is compressed at build time and split by page (#602)" (#990)

Compression is done **once, by the build**, not by the hub on each request: a hub on a Pi Zero 2 W, the floor of ARCH-8, has no CPU to spare. The build writes `.br` and `.gz` next to each compressible file and the hub serves the one the browser accepts (`internal/hub/static.go`); the cost is the binary carrying three copies of the scripts and styles (the compressed ones are about a quarter of the original). Pages a first visit does not open are loaded on demand, so the first script is smaller. The `Content-Security-Policy` is unchanged (SEC-11). The `@fontsource-variable/archivo` and `@fontsource/ibm-plex-mono` packages were never imported and are removed.
