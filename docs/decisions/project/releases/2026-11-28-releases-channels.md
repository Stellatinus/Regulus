# Releases and channels

- **Status:** decided
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UPD-9, SEC-8
- **Moved from:** `docs/decisions.md`, "Releases and channels" (#990)

Three channels: **stable** (`v0.3.0`), **beta** (`v0.3.0-beta.N`; `-rc.N` counts as beta) and **alpha** (`v0.3.0-alpha.N`; any other pre-release counts as alpha, so an unknown kind never reaches a more cautious channel). Each channel also offers the more stable ones: alpha sees everything, beta sees betas and releases, stable only releases. A hub starts on the channel of the version it runs.

Releases are published from the Actions tab (**Publish release**), not by typing tags, so that versions always follow SemVer order: a version goes through its alphas, then its betas, then the release, and no alpha comes after a beta of the same version. The workflow refuses a commit on which CI has not passed. It must start the release workflow **on the tag**, because the hub only trusts a signature made by `release.yml@refs/tags/<tag>` (SEC-8).

**Branches, and what happens to old pre-releases (decided 2026-11-25 by the maintainer; #442).** Branches are for development, one per issue, merged into `main` by pull request, and for stable versions: when a stable version such as `1.0.0` is released, a branch for it is kept (`release/1.0.0`, the name is mine, not the maintainer's: change it here if they prefer another) and development goes on in `main`. No stable release exists yet, so no release branch exists. The alphas and betas published so far are deleted once a stable version exists, and the stable ones are kept; the maintainer decides from the download counts shown by GitHub and believes they are the only person who installed the alphas (not checked here). **Not decided:** whether an older stable version gets fixes at all, and how a fix would be tagged: the release workflow accepts only a commit on `main` (#207), so a tag on a release branch is refused today (#438). **Not done, and not to be done before it is checked:** deleting releases (UPD-9). Hubs read the list of releases and the signed `latest.json`, `install.sh --version` and the update helper download a release by its tag, and a rollback or a late agent needs its target to exist (#439).
