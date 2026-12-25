# Apps: the validator accepts the requests of the design (#760)

- **Status:** decided
- **Issues:** #760
- **Date:** 2026-12-10 (first in git history)
- **Principles:** ECO-1, ARCH-7, ARCH-6
- **Contradicts:** ECO-1: Regulus now provides `regulus app check --json` as the single validator (#1056); Regulus-Apps#21 made `appctl` and its CI use it for the manifest rules, but `appctl` alone still checks `settings.yaml` (#746) (see [Plugin check command](../plugins/0500-plugin-check-command-index-fixture-pinned-identity.md))
- **Moved from:** `docs/decisions.md`, "Apps: the validator accepts the requests of the design (#760)" (#990)

- **The three keys of the design are accepted, not ignored.** `x-regulus.publish`, `limits` and `backup` were decoded as `*yaml.Node` in a decoder with `KnownFields(true)`, which reads a pointer to a node as a struct and refuses every key inside it: a manifest written as `docs/apps.md` shows it was refused with `regulus_key`, `field host not found in type yaml.Node`. They are now typed structs (`RegulusPublish`, `RegulusLimits`, `RegulusBackup`), checked field by field, and each refusal says which key and why. Found while writing the first app, ntfy (Regulus-Apps).
- **The range of Regulus versions is in the manifest, not only in the catalog.** `x-regulus.regulus` (`>=0.4.0`) is accepted and validated with the parser a plugin's `requires` uses, and `catalog.yaml` of Regulus-Apps no longer carries it. Reason: it is a statement about the manifest itself (which core can run it), it must travel with the manifest into the signed index, and the hub already refuses an app version whose range does not contain its own (`internal/store`, `CheckAppVersion`). Two places would have drifted (ARCH-7).
- **`size_hint` and `prompt` are accepted too.** Both are in the design (`docs/apps.md`, the example and the gaps table) and in the manifests of the first apps, so refusing them was the same bug: a volume may say how much space it is expected to take, and a secret may be typed by the administrator at install time instead of generated. `resources` stays refused on purpose (not supported yet, #739).
- **What is left between the two validators** (Regulus and `appctl` of Regulus-Apps) is now one difference: this validator accepts the volume role `cache` and the key `requires`, and `appctl` refuses both. The design has both, so `appctl` is the one to align, in that repository; the drift list of #760 is answered by this section.
- **A size in a manifest is binary** (`1GB` means `1GiB`), as in the configuration of the hub: what an author writes is what is reserved. A fraction of a byte is refused.
