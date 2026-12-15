# The package lifecycle runs in CI (#400)

- **Status:** decided
- **Issues:** #400
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ENG-4, ENG-1, UPD-1
- **Contradicts:** ENG-4, for the older version of the upgrade checks, which is a stand-in and not the bytes of a real older release (#1048)
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **The package lifecycle runs in CI (#400).** `scripts/test-package.sh` installs the snapshot `.deb` in plain `ubuntu:22.04`, `24.04` and `26.04` containers (the scripts skip systemd when `/run/systemd/system` is missing): user, group, modes, an edited `config.yaml` kept, the loopback rule of #397, remove then install, purge. The older version for the upgrade checks is a stand-in built from the same scripts. Not covered: the units under real systemd, SELinux, the `.rpm` and arm64 (#273, #401). The script was written without a container runtime in the session that added it and had not been run then: the first CI run was its first run. It now runs in the CI jobs "Package lifecycle (ubuntu:22.04)", "(ubuntu:24.04)" and "(ubuntu:26.04)", which passed on `main` on 2026-12-14. Applies ENG-1: these containers do not verify those systems.
