# Encrypted app config migration and Portainer/Compose import (#1348)

- **Status:** decided
- **Issues:** #1348
- **Date:** 2026-12-28
- **Principles:** SEC-4, SEC-6, ECO-3, ECO-4

## Decision

1. **Regulus-to-Regulus encrypted export/import** reuses `internal/backup`'s `filippo.io/age` scrypt passphrase envelope (`SealWithPassphrase` / `OpenWithPassphrase`, `SEC-6`). Exported bundles store **only configuration values that deviate from manifest defaults**, plus app secrets sealed inside the encrypted bundle.
2. **Dual / step-up authorization (`SEC-4`):** exporting or importing app bundles from the API requires an authenticated admin session with step-up re-authentication (`apps.manage` + `RequireStepUp`) and an explicit export passphrase; CLI export/import requires host access and the passphrase.
3. **Per-app node placement on import:** import asks per app which target node should run it. When multiple nodes exist, the hub suggests the best target based on node capabilities and resources (Docker ready, memory, disk); when only one node exists, the suggestion is skipped.
4. **Portainer / Docker Compose guided importer:** reuses `apps.Analyze` (`ARCH-6`) and strictly enforces `ECO-3`. Disallowed features (`privileged: true`, `network_mode: host`, host bind mounts, `build:`) are never silently stripped; they are reported as refusals with actionable mapping suggestions (`{{ volume.* }}`, `{{ port.* }}`, `{{ secret.* }}`).
