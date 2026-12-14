# Agent certificate renewal: a new key, and the pair in one file (#653)

- **Status:** decided
- **Issues:** #653
- **Date:** 2026-12-01 (first in git history)
- **Principles:** to be filled in by #998
- **Moved from:** `docs/decisions.md`, "Agent certificate renewal: a new key, and the pair in one file (#653)" (#990)

A renewal now rotates the key. Key and certificate are two files and cannot be replaced atomically, so the renewed pair is written to **one file** (`agent.next.pem`, a temporary file renamed into place, then the directory flushed) and the old `agent.key` and `agent.crt` are not touched until the agent has been **accepted by the hub with the new pair** (the first welcome of a session whose handshake presented it: `Options.Connected` calls `Credentials.Confirm`). Confirming writes the new key and then the new certificate, each whole, and only then removes the next file; at start a whole next file wins over the two files, so a crash between the writes leaves a pair that works and the next start finishes the job. A next file that is damaged, or whose certificate is not for this agent, this CA or its own key, is ignored and the old pair is used. The hub needed no change: it already keeps the replaced certificate valid for seven days and until the new one has connected, and a CSR may carry any P-256 key. **Not built:** falling back to the old pair when the hub refuses the new one after a successful local check (the hub issued it, so that only happens if the agent was revoked, which refuses the old pair as well). Tested in the hub's suite (the three crash points); the **kill -9 on a real machine** at each step is in the test issue for #128.
