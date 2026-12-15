# Managers: containers (#289)

- **Status:** partly superseded
- **Superseded by:** [Apps: Docker detection and install, custom apps, a root helper for the runtime, any node](../apps/0737-apps-docker-detection-install-custom-apps-root-helper.md): Regulus installs Docker on demand from the distribution's packages, and uses Docker only (Podman is detected for display, so "rootless Podman preferred" is not built)
- **See also:** [the channel between the hub and apps (#731)](../apps/0731-app-hub-channel-and-automatic-ntfy-setup.md): the socket rule here is unchanged; the note that apps stay isolated from the hub is replaced there
- **Issues:** #289
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ECO-3, ARCH-8, ARCH-4
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Managers, #289: Containers: Docker or Podman as one backend per server, Compose as the format, Kubernetes out; rootless Podman preferred; the agent never gets the runtime socket and an app can never ask for privileged, host network or the socket (ECO-3); operations are a closed list in the root helper (ARCH-4); Regulus detects the runtime and does not install it. Resolves the first item of #113.** See `docs/managers-and-apps.md`.
