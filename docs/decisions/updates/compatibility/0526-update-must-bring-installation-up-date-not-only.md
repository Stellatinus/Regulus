# An update must bring the installation up to date, not only the executable (2026-11-26, #526)

- **Status:** decided
- **Issues:** #526
- **Date:** 2026-11-26
- **Principles:** UPD-1, UPD-6, ARCH-3, ENG-5, ARCH-7
- **Contradicts:** ARCH-3: `host-sync` runs as root through the `ExecStopPost` of the update helper's path-unit service, not through the unified root helper (being rewritten in #1013)
- **Moved from:** `docs/decisions.md`, "An update must bring the installation up to date, not only the executable (2026-11-26, #526)" (#990)

**What was found.** The first real run of the plugin store, on a hub installed with 0.1.0-alpha.1 and updated from the dashboard to 0.4.1-alpha.1: the Store listed Disks, and installing it waited forever, because `regulus-plugin-apply.path`, the plugins directory and `plugins_dir` did not exist on that machine. The updater replaces only `/usr/bin/regulus`; the rest is put there by the package or `install.sh`.

**Decision (maintainer), now UPD-1.** **How:** `regulus host-sync` (`internal/hostsync`), idempotent and run as root after every update through the `ExecStopPost` of `regulus-update.service`, which every installation with dashboard updates has had since the unit was created, so no old unit file has to change. It runs with the new executable (systemd starts `update-apply --recover` after the old helper has replaced it). The unit files it may write are embedded from `packaging/` (`packaging/embed.go`), so they cannot drift from the package's. **Rules:** it checks before it changes (ENG-5); it never overrides a value the administrator set (UPD-6) (a `plugins_dir` line in the environment file, even empty, or the key in `config.yaml`, ends the matter); it restarts the hub only when it just added a setting the hub reads at start; a failure never fails the update. **Rejected:** (1) making the Store page install the units: the hub is unprivileged and must stay so (ARCH-3); (2) putting the step in the old helper (`update-apply` itself): the helper that runs an update is the old code, it cannot know what the new version needs; (3) asking administrators to reinstall or to run commands by hand (UPD-1). **Written for contributors** in AGENTS.md, CONTRIBUTING.md and `docs/updates.md`.

**Open:** the same for the agent's own files when it has any; whether `install.sh` and the post-install script should call `host-sync` instead of repeating the steps (one place for the list; since #378 they run it after their own steps, for the drop-ins of a custom `data_dir`, see [0378](../helper/0378-updates-custom-datadir-sboms-packages-rebuild-tag-policy.md)); the Store page still offers Install on a hub whose helper is missing and the dialog does not show the timeout (#524).
