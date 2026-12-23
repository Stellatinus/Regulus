# The package lifecycle runs in CI (#400)

- **Status:** decided
- **Issues:** #400, #1048
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ENG-4, ENG-1, UPD-1, SEC-8, ARCH-6
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **The package lifecycle runs in CI (#400).** `scripts/test-package.sh` installs the snapshot `.deb` in plain `ubuntu:22.04`, `24.04` and `26.04` containers (the scripts skip systemd when `/run/systemd/system` is missing): user, group, modes, an edited `config.yaml` kept, the loopback rule of #397, remove then install, purge. The upgrade checks start from published releases (below). Not covered: the units under real systemd, SELinux, the `.rpm` and arm64 (#273, #401). The script was written without a container runtime in the session that added it and had not been run then: the first CI run was its first run. It now runs in the CI jobs "Package lifecycle (ubuntu:22.04)", "(ubuntu:24.04)" and "(ubuntu:26.04)", which passed on `main` on 2026-12-14. Applies ENG-1: these containers do not verify those systems.

## The older versions are published releases (#1048, 2026-12-22)

- **The upgrades start from the real bytes of older releases (ENG-4):** the `.deb` of the latest published release, pre-releases included, and that of `v0.2.0-alpha.1` for the loopback rule of #397, which needs a release older than 0.3.0.
- **Verified before it is installed (SEC-8):** the signature of `checksums.txt` for `release.yml` of this repository at that exact tag, then the checksum of the `.deb`. Download, order of versions, checksum and identity come from `packaging/install.sh` (ARCH-6). The signature is checked by `cosign` if present, else by `regulus verify-release` of the package built from this checkout, not by the downloaded package: unlike the installer's fallback, a release never verifies itself.
- **A stand-in only by name (ENG-4).** When a release cannot be downloaded the test fails, unless `REGULUS_TEST_PACKAGE_STANDIN=1` is set; the script then says that a stand-in took its place. CI does not set it. A release that is downloaded and does not verify (its signature missing included) fails in every case.
- **Snapshot versions carry `+SNAPSHOT-<commit>`** (`.goreleaser.yaml`). GoReleaser's default `-SNAPSHOT-` is a pre-release, which after a stable release would sort before it and turn the upgrade into a downgrade. The test fails if the package under test is not newer than the latest release.
- **What this makes CI depend on:** GitHub Releases being reachable. Deleting old pre-releases (#439) must change the pinned `v0.2.0-alpha.1`: the test would fail until then.
