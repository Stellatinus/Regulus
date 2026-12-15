# Backup node: through the hub, ciphertext only (#166)

- **Status:** decided
- **Issues:** #166
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-2, NODE-3, NODE-2, ARCH-5, SEC-8
- **Contradicts:** SEC-2, `backup-storage` under the two-key rule is outside the approved two-key set (being rewritten in #1018); NODE-3, the backup node as a node type rather than a preset over capabilities (being rewritten in #1017)
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Backup node: through the hub, ciphertext only (#166).** It connects to the hub only and cannot contact other nodes. The first version pushes the hub's `age` archive over the node's agent connection; server data with restic is relayed by the hub later. Keys stay with the hub, so a stolen backup node reveals nothing; the node enforces a quota and the hub keeps the file and retries when it is offline or full, with alerts. A restore is level 3, never starts a second active hub, and is never available from the phone. Capability `backup-storage` under the two-key rule. See `docs/node-types.md`.
