# The embedded Sigstore root: not harmless when stale (#214, partly done)

- **Status:** partly done
- **Issues:** #214
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-8, UX-2, UPD-2, ENG-1
- **Contradicts:** SEC-8 (stale signed metadata is refused): when TUF cannot be reached, verification falls back to the embedded snapshot of the Sigstore root, however old, even when an attacker blocks TUF (no issue yet)
- **Moved from:** `docs/decisions.md`, "The embedded Sigstore root: not harmless when stale (#214, partly done)" (#990)

- **The old comment was wrong.** `signature.go` said a stale snapshot "only makes verification fail, never pass". After a key revocation or rotation a stale root keeps trusting keys and authorities Sigstore has retired, so a signature the live root refuses could pass. Corrected in the code.
- **Done:** (1) the fallback is no longer silent (UX-2): `PublicTrustReporting` calls back when the source changes; the hub logs a warning once, the Updates page shows the reason (`trust_fallback`, English and Italian), the agent logs it; the embedded snapshot is retried every hour instead of every 12 (`trustRetryEmbedded`), so the warning clears soon after the network is back. (2) A weekly workflow runs `cmd/refresh-trusted-root` (the TUF fetch, written in a stable layout and compared by data, not by bytes) and opens a pull request when the root changed; a pull request made with the workflow's own token does not start CI, which the workflow says. The snapshot in the repository was compared with the live root when this was written: identical.
- **Not done: the hub serving its current root to agents.** An agent that needs no internet today waits for the TUF fetch (up to 20 s) the first time it verifies and then uses its snapshot, whose cache never updates. The fix is a new RPC (or a field of the update offer) that carries the hub's root over the mTLS channel, which touches `proto/` and `docs/versioning.md` (UPD-2); it is its own issue, so #214 stays open for it.
- The fallback still applies when TUF is blocked by an attacker: it is shown now, not prevented. Refusing to verify with a snapshot older than some age is possible and was not chosen: a hub with no internet would then never update at all.
