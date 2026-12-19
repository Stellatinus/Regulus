# Agents that are too old: an update-only session (audit issue #212)

- **Status:** decided
- **Issues:** #212, #1051, #1215
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UPD-3, UPD-7, NODE-8, UPD-2, SEC-8, ENG-1, GOV-2
- **Moved from:** `docs/decisions.md`, "Agents that are too old: an update-only session (audit issue #212)" (#990)

Before, an agent more than one release series behind (or speaking a protocol the hub dropped) was refused, and updates travel over that same connection: a server that was off for a few months could only be brought back with a terminal and a new enrollment token. Options weighed, and why:

- **Force every agent to update before the hub** (the hub refuses to update while one is behind): one switched-off machine would freeze the updates of the whole network (NODE-8). Rejected.
- **Widen the window** (accept 3 series instead of 2): only moves the cliff. Rejected.
- **Let the agent fetch the newest release from the internet by itself**: agents need no internet today (they get the release from the hub over mTLS), and many are not allowed to reach it. Rejected.
- **Chosen: an update-only session on a frozen update contract.** The hub admits an *enrolled* agent that is too old with `Welcome.update_only`; in that session only `Hello`, `Welcome`, `Heartbeat`, `Ping`, `ApplyUpdate`, `CommandResult` and `FetchUpdate` are used, and their meaning never changes in any protocol version (UPD-3; `protocol.UpdateContract` stays 1, tested). The update goes straight to the hub's version. An old agent that does not know the field keeps sending metrics; the hub drops them, because their format may have changed. The hub refuses every other command for that agent (`ErrUpdateOnly`).
- **Still refused:** an agent with no certificate (nothing enrolled, nothing to update), and an agent newer than the hub (the hub is the one to update, UPD-7).
- **Not solved by this:** an agent that cannot verify today's signatures (a build that trusts the old repository identity, see [Signing identity across a move](../../supply-chain/signing/0392-signing-identity-across-move.md)) or that has no update helper: `install.sh` once. Both are said in the documents and the dashboard. **Maintainer decision (#1051):** accepted as a historical manual-reinstall exception for old pre-releases, with follow-up [#1215](https://github.com/Stellatinus/Regulus/issues/1215) to archive/remove them after `1.0.0`; the `docs/principles.md` exception note awaits a `principles-approved` PR (`GOV-2`).
- **Not verified on a real machine:** a real agent of an old release against a new hub. The end-to-end test (#233) checks the refusal of another protocol version over the real listener with a hand-made Hello, not an old binary.
