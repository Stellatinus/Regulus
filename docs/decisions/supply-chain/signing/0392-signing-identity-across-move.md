# Signing identity across a move (#392)

- **Status:** decided
- **Issues:** #392
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UPD-9, SEC-8, UPD-3, ENG-4
- **Contradicts:** UPD-3: a server on `v0.1.0-alpha.1` or `v0.2.0-alpha.1` trusts the old signing identity and comes back only by `install.sh`, not by update (#1051; the maintainer chose on 2026-11-25 not to build a way for these two releases, see [The repository moved](0231-repository-moved-audit-issue.md))
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Signing identity across a move (#392).** v0.1.0-alpha.1 and v0.2.0-alpha.1 are signed as `CodexCircle/Regulus`, v0.3.0-alpha.1 as `Stellatinus/Regulus`, and an installed server pins the identity of its own build, so the older ones cannot update to the newer ones by a rollout; this is written in `docs/releases.md` (a table) and `docs/updates.md`, with the manual way (the installer of the new release). **No permanent allowlist of identities (SEC-8):** it would let whoever controls an abandoned organization sign for every server, and it would not help the servers that already exist, which cannot learn a new identity from a release they refuse. A future move needs a bridge release (UPD-9; signed by the old identity, accepting the new one) installed before the first release of the new identity. **The hub does not hide servers it expects to fail:** the only fact it has is the version number, and a hard-coded cut-off would be wrong the day another move happens; the rollout fails for them with the signature message and stops. `TestUpdateOfAnOlderAgentOverMTLS` skips with this reason and will run to the end on the first pair of releases signed by the same identity (v0.3.0-alpha.1 and the next one).
