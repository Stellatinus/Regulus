# Capabilities: consent is part of the model (audit issue #317)

- **Status:** decided
- **Issues:** #317
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-2, SEC-1, NODE-3
- **Contradicts:** SEC-2, the consent set is `relay`, `notifications`, `authentication` (and `inbound-listener`) in `internal/capability` instead of the approved two-key set (being rewritten in #1018)
- **Moved from:** `docs/decisions.md`, "Capabilities: consent is part of the model (audit issue #317)" (#990)

The draft `internal/capability` turned `relay` and `inbound-listener` on in the gateway preset, while [node-types.md](../../../node-types.md) called them opt-in, and `Has(Relay)` was true without the node's agreement: code written later against it could open a public listener on a node that never agreed. Choices (the package is still a draft that nothing calls):

- **Consent is modelled, not left to callers.** `Resolve(preset, override, allowed)` takes the node's `allow` list (as the node reported it) and returns only the effective set: a capability that needs consent is in it only when assigned **and** allowed; otherwise it is in `Withheld` ("assigned, not allowed by the node"). `Defaults(p)` is `Resolve` with no override and an empty list, so no preset reports an exposure capability by default. **Rejected:** only removing relay from the gateway defaults: it would agree with the table but `Has` would still mean "the hub said so", and the next exposure capability would have the same hole.
- **The gateway preset still assigns `relay` and `inbound-listener`**: choosing the type is the hub's key, as in [node-type-changes.md](../../../node-type-changes.md) (`--allow gateway` writes `relay`); the table in node-types.md now says `consent` for them and keeps `opt-in` (administrator **and** node) for `notifications` and `authentication`.
- **The listener follows the capabilities**: `inbound-listener` is effective only while a consent-needing capability is effective (`PermissionNeedsConsent`), because `allow` names capabilities only.
- **Unknown names are refused** in an override and in the allow list (`ErrUnknown`), and the allow list may hold only capabilities that need consent (`ErrNoConsentNeeded`), as node-type-changes.md says for the file.
