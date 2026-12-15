# Backup node: through the hub, ciphertext only (#166)

- **Status:** decided
- **Issues:** #166
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-2, NODE-1, NODE-3, NODE-2, ARCH-5, SEC-8, UPD-2
- **Contradicts:** SEC-2, `backup-storage` under the two-key rule is outside the approved two-key set (being rewritten in #1018)
- **Reworked:** 2026-12-15 (#1017): the backup node is a preset over capabilities (`backup-storage`, ...) in the hub registry on a node whose one role is `agent` (NODE-1, NODE-3)
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Backup node: through the hub, ciphertext only (#166).** "Backup Node" is a **preset** over capabilities in the hub registry (#160), applied by an administrator to an ordinary agent; it is not a role and not a node type the node declares (NODE-1, NODE-3). It connects to the hub only and cannot contact other nodes. The first version pushes the hub's `age` archive over the node's agent connection; server data with restic is relayed by the hub later. Keys stay with the hub, so a stolen backup node reveals nothing; the node enforces a quota and the hub keeps the file and retries when it is offline or full, with alerts. A restore is level 3, never starts a second active hub, and is never available from the phone. Capability `backup-storage` under the two-key rule (being reviewed in #1018). Nothing is built yet, so no installation has to be migrated; when it is, the capability is add-only, an agent that does not report it is "not reported" and is never offered backup commands (UPD-2), and anything it adds outside the executable comes through `host-sync` (UPD-1). See `docs/node-types.md`.
