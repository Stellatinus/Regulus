# Principles above decisions (#980, 2026-12-13 and 2026-12-14)

- **Status:** decided
- **Issues:** #980
- **Date:** 2026-12-13
- **Principles:** GOV-1, GOV-2, GOV-3
- **Moved from:** `docs/decisions.md`, "Principles above decisions (#980, 2026-12-13 and 2026-12-14)" (#990)

The maintainer approved a layer above this file: [principles.md](../../../principles.md), one file in this repository that binds all four repositories (Regulus, Regulus-Apps, Regulus-Automations, Regulus-Plugins). A decision records a choice made inside the principles and names the ids it applies; a choice that recurs and is meant to bind future work is promoted to a principle by the maintainer (GOV-3). The first text (64 principles in eight chapters) was drafted from an audit of every section of this file and of the maintainer's decisions on the open `[Design]` issues of 2026-12-13 and 2026-12-14, and approved on 2026-12-14, with two answers of the maintainer written into it: a pure hub keeps its built-in agent with the minimal units (NODE-1), and what a person's permissions do not allow is hidden while an administrator sees every feature with the reason it is unavailable (UX-3).

**Protection (all three approved):** AGENTS.md of the four repositories ("Principles come first"); `.github/CODEOWNERS` naming the maintainer for the file and for what protects it; the CI job "Principles guard" (`scripts/principles-guard.sh`), which fails a pull request that changes a protected file unless it carries `principles-approved` put on by a user with the admin or maintain role. The workflow runs the script of the base commit, so a pull request cannot weaken the check that judges it; on the pull request that adds the guard the base has none, and the check passes with a notice. *Rejected:* a `paths` filter on the workflow (a required check that is skipped blocks every other pull request). *Not done here, on the maintainer's request:* the full process for issues and pull requests that propose a principle change (#1004) and the branch protection settings that make the check and the Code Owner review required (#1005); until #1005, the guard and CODEOWNERS report but do not block.

**What the audit found:** features built or designed before the principles that contradict them have one issue each (#1006 to #1022). The principles guide how a feature is built, not whether it exists: each issue keeps the feature and rewrites how it works. This file is split into one file per decision by #990, and each category is then checked against the principles (#991 to #1003).
