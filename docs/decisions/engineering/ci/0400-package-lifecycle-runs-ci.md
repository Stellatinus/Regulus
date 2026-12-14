# The package lifecycle runs in CI (#400)

- **Status:** decided
- **Issues:** #400
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #992
- **Moved from:** `docs/decisions.md`, "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **The package lifecycle runs in CI (#400).** `scripts/test-package.sh` installs the snapshot `.deb` in plain `ubuntu:22.04`, `24.04` and `26.04` containers (the scripts skip systemd when `/run/systemd/system` is missing): user, group, modes, an edited `config.yaml` kept, the loopback rule of #397, remove then install, purge. The older version for the upgrade checks is a stand-in built from the same scripts. Not covered: the units under real systemd, SELinux, the `.rpm` and arm64 (#273, #401). The script was written without a container runtime in the session that added it and has not been run yet: the first CI run is its first run.
