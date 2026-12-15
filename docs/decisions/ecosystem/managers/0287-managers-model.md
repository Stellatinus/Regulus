# Managers: the model (#287)

- **Status:** decided
- **Issues:** #287
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ARCH-4, ARCH-3, ARCH-8, UX-7, SEC-4
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Managers, #287: The model: a contract in the core, one backend per manager detected by the agent, observation in the core, changes as a closed list of core operations run by the root helper (not plugins), four guard levels (read, reversible, can lock out with an automatic revert, destroys data with typed name and delay), observe first.** See `docs/managers-and-apps.md`.
