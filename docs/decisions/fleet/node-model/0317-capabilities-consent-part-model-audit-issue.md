# Capabilities: consent is part of the model (audit issue #317)

- **Status:** decided
- **Issues:** #317, #1018
- **Date:** 2026-11-28 (aligned with SEC-2 in #1018, 2026-12-21)
- **Principles:** SEC-2, SEC-1, NODE-3
- **Moved from:** `docs/decisions.md`, "Capabilities: consent is part of the model (audit issue #317)" (#990)

The draft `internal/capability` turned `relay` and `inbound-listener` on in the gateway preset, while [node-types.md](../../../node-types.md) called them opt-in, and `Has(Relay)` was true without the node's agreement: code written later against it could open a public listener on a node that never agreed. Choices:

- **Consent is modelled, not left to callers.** `Resolve(preset, override, allowed)` takes the node's `allow` list (as the node reported it) and returns only the effective set: a capability that needs consent is in it only when assigned **and** allowed; otherwise it is in `Withheld` ("assigned, not allowed by the node"). `Defaults(p)` is `Resolve` with no override and an empty list, so no preset reports a two-key capability or permission by default.
- **Aligned with the approved two-key set (SEC-2, #1018).** `consentTable` in `internal/capability` classifies every known capability explicitly:
  - **Two-key (hub grant + local opt-in):** `privileged-actions`, `workloads`, `relay`, `authentication`, and `notifications`.
  - **On by default (#169):** `report`, `inventory`, and `self-update`.
  - **Hub-assigned:** `plugin-runtime` and `backup-storage`.
- **Permissions follow their matching capability (SEC-2).** `inbound-listener` is effective only while at least one access-gateway capability (`relay`, `notifications`, or `authentication`) is effective; `privileged-actions` permission is effective only while the `privileged-actions` capability is effective.
- **Unknown names are refused (SEC-1)** in an override, in the allow list (`ErrUnknown`), and in `ConsentClassOf`, and the allow list may hold only capabilities that need consent (`ErrNoConsentNeeded`).
