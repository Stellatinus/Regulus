# The repository moved (audit issue #231)

- **Status:** decided
- **Issues:** #231
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-8, UPD-9, ARCH-7, UPD-3, ENG-1
- **Contradicts:** UPD-3: a server on `v0.1.0-alpha.1` or `v0.2.0-alpha.1` trusts the old signing identity and comes back only by `install.sh`, not by update (no issue yet; the maintainer chose on 2026-11-25 not to build a way for these two releases, below)
- **Moved from:** `docs/decisions.md`, "The repository moved (audit issue #231)" (#990)

The repository moved from `CodexCircle/Regulus` to `Stellatinus/Regulus`. Releases are signed with the identity of the release workflow of the repository that ran it, and the hub, the agents and the root helper accept only `update.Repository` (`internal/update/signature.go`), so the move needed a change in code, not only in links:

- **One name in Go code (ARCH-7):** `update.Repository` feeds the release feed (`hub.ReleaseRepo`) and the signature identity. `packaging/install.sh` (`REPO`) and the documents repeat it; `TestNoStaleRepositoryName` fails when the old address is left in any text file, and `TestInstallerUsesTheReleaseRepository` checks the installer.
- **`v0.2.0-alpha.1` is signed by the new repository** (checked in its Sigstore certificate), but the binary of that release still trusts the old identity. A server running it **cannot update itself** to any later release: reinstall with `install.sh` from the new release (see [Updates](../../../updates.md)). Releases up to `v0.1.0-alpha.1` were signed by the old repository.
- **No migration tool for `v0.1.0-alpha.1` and `v0.2.0-alpha.1` (2026-11-25, the maintainer):** the maintainer believes they are the only person who installed these releases, so no effort goes into a way to update them from inside. The way up is `install.sh` of a newer release, which keeps the data. It was run on a real VM for a hub of `v0.1.0-alpha.1` going to `v0.3.0-alpha.1` (users, roles, the audit log and the dashboard address were kept; see [Verification status](../../../verified-systems.md#verification-log)); it was not run for `v0.2.0-alpha.1`, and a hub of `v0.1.0-alpha.1` was seen refusing the automatic update to `v0.3.0-alpha.1` for the signature identity, as described here.
- **Why not trust both names (SEC-8):** a name that can be registered again by someone else would let a stranger sign releases that every installed hub accepts. Only the current repository is trusted.
- **The Go module path stays `github.com/CodexCircle/Regulus`** on purpose: it is an import path, nobody downloads the module from it, and renaming it touches every import and the generated code (regenerating needs `make proto`). It can be renamed later in one mechanical pull request; until then it is the only place where the old name remains, together with the product name "CodexCircle Server Manager", which the maintainer will decide on separately (see the naming plan in the [glossary](../../../glossary.md)).
