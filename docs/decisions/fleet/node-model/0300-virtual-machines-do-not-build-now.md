# Virtual machines: do not build, for now (#300)

- **Status:** decided
- **Issues:** #300
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ECO-3, ARCH-8, ENG-3
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Virtual machines: do not build, for now (#300).** Containers and a separate machine as a node cover what the project is for; a VM would need the storage, firewall and backup managers first, none of which exist. Nothing in the design assumes containers are the only workload, so libvirt can be added later as one more manager. Revisit when a guest is needed that no container or machine can replace and those three managers exist. No implementation issue.
