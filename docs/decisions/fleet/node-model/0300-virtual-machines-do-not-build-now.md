# Virtual machines: do not build, for now (#300)

- **Status:** partly superseded
- **Issues:** #300, #632
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ECO-3, ARCH-8, ENG-3
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)
- **Superseded by:** [Virtual machines: build them after 1.0 (#632)](0632-virtual-machines.md)

- **Virtual machines: do not build, for now (#300).** Containers and a separate machine as a node cover what the project is for; a VM would need the storage, firewall and backup managers first, none of which exist. Nothing in the design assumes containers are the only workload, so libvirt can be added later as one more manager. Revisit when a guest is needed that no container or machine can replace and those three managers exist. No implementation issue.

**Changed on 2026-12-14 (#632).** The maintainer decided that VMs are wanted, in the Backlog after `1.0.0`. The "do not build" part is superseded; the reasons above still explain why the work comes after the first stable release. See [the new decision](0632-virtual-machines.md) and [the design](../../../virtual-machines.md).
