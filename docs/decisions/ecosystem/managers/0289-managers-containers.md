# Managers: containers (#289)

- **Status:** decided
- **Issues:** #289
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #1001
- **Moved from:** `docs/decisions.md`, "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Managers, #289: Containers: Docker or Podman as one backend per server, Compose as the format, Kubernetes out; rootless Podman preferred; the agent never gets the runtime socket, operations are a closed list in the root helper; an app can never ask for privileged, host network or the socket; Regulus detects the runtime and does not install it. Resolves the first item of #113.** See `docs/managers-and-apps.md`.
