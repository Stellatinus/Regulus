# CI: documents-only changes and a shorter critical path (#488)

- **Status:** decided
- **Issues:** #488
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ENG-5, ARCH-7, ENG-1
- **Moved from:** `docs/decisions.md`, "CI: documents-only changes and a shorter critical path (#488)" (#990)

A pull request that changed only a document waited 5 to 7 minutes and used 25 runner-minutes. Choices:

- **Skip by what changed, not by a `paths-ignore` of the workflow.** A workflow skipped by `paths-ignore` leaves its required checks "expected" and the pull request cannot be merged. Jobs are skipped inside a workflow that always runs, from a `changes` job; skipped jobs count as passed for required checks. A documents-only change is decided by a tested script (`scripts/ci-changes.sh`) that fails safe: when it cannot decide, everything runs (ENG-5). A push to `main` and a manual run always run everything.
- **Matrix jobs skip steps, not the job**, because a matrix job skipped before expansion is reported under its unexpanded name and a required check on the real name would never be satisfied.
- **The old job name stays.** The Go job was split into three parallel jobs and `Go (lint, vet, test)` remains as the job that passes when they do, so no required check on a name breaks. `All checks` is the single check to require in the future. Neither was verified against the repository's real branch protection (a setting, not a file).
- **No cancel on `main`.** A cancelled run on `main` is not a pass, and the release workflow needs a pass on the tagged commit (#207).
- **Not done:** dashboard-only gating, and speeding up the slowest tests (the larger gain): both need a decision and a list nobody has made. (Dashboard-only gating was decided later, on 2026-12-02: the last point below. Speeding up the slowest tests is still not done.)
- **A dashboard-only change skips the backend too (decided 2026-12-02).** `scripts/ci-changes.sh` also prints `dashboard_only` and `skip_backend`. The earlier note "the Go jobs may depend on the built dashboard" was checked: `internal/webui/dist` holds only a `.gitkeep` in the repository, the Go tests and the end-to-end test run without a dashboard build (`Makefile`, `make e2e`), and nothing in Go reads `dashboard/`. So the Go jobs, PostgreSQL, mTLS end to end, packages, `goreleaser check`, the scripts tests and protobuf are skipped; the dashboard job, the browser tests, the build and the reproducible build run. Not by Go package, because a map of imports would have to be kept true by hand (ARCH-7). Not verified: that a dashboard-only pull request has run on GitHub with this layout.
