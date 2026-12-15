# System packages (apt): observe, then three fixed operations (#451)

- **Status:** partly superseded
- **Superseded by:** [Apt: the package `regulus`, chosen packages and live progress](0683-apt-package-regulus-chosen-packages-live-progress.md), for "no request carries a package name": `apt.upgrade_selected` carries the names chosen (#711, 2026-12-09)
- **Issues:** #451
- **Date:** 2026-12-02 (first in git history)
- **Principles:** ARCH-4, ARCH-3, SEC-2, UPD-8, UPD-2, ARCH-8, ENG-1
- **Contradicts:** ARCH-3 and SEC-2, a path-unit helper of its own and no local opt-in (being rewritten in #1007)
- **Moved from:** `docs/decisions.md`, "System packages (apt): observe, then three fixed operations (#451)" (#990)

**Decided by the maintainer (2026-12-02), built in #451.** The Updates page manages two kinds of software per server: Regulus Mesh and the operating system's packages through apt. What was chosen, and why:

- **Installs of arbitrary programs are out** (the maintainer's option (c): leave them to the app catalog). A page that installs any package by name is a remote root shell with a list of names; the only operations are the three that change what is installed already: refresh the lists, upgrade, upgrade the security ones. No request carries a package name, a repository or a command line.
- **Privilege through fixed operations only.** The agent leaves a request naming `apt.update`, `apt.upgrade` or `apt.upgrade_security`; a root helper (`regulus apt-apply`, started by a path unit like the update helper) validates the name against that list and runs the command that belongs to it. For the security upgrade the helper reads the names from apt itself, as root, checks each against what a package name can be, skips held packages, and passes `--only-upgrade --no-remove`. A compromised agent can at worst start an upgrade or a refresh, which is what an administrator may do from the page (ARCH-4). It extends the mechanism of the update helper (directory convention, hardened JSON reading, lock) but has units of its own: apt must write `/usr`, `/etc` and `/var`, which the update helper's sandbox forbids.
- **Refresh and upgrade are separate steps** and the hub refuses an apply for lists older than an hour, so an administrator sees what a refresh found before anything is installed. The confirmation shows the dry run (`apt-get -s upgrade`) taken at the last reading.
- **Observation is unprivileged and reported only when it changed:** `Heartbeat.apt = 4` and the commands `AptRefresh = 7`, `AptUpgrade = 8` (numbers 3, 5 and 6 belong to another change of the same files). Nothing is stored in the database: the state lives with the connection and the run in memory, and the audit log keeps the history.
- **The maintenance window advises.** It exists (it bounds Regulus's own automatic mode). Tying a manual apply to it would stop an administrator from fixing a vulnerability at 14:00; the dialog says "outside the window" and lets the person go on. This differs from the "from a maintenance window" of the earlier design in [managers-and-apps.md](../../../managers-and-apps.md#system-updates-298), which is amended.
- **The reboot stays out.** The page says "Restart required" and that Regulus does not restart servers.
- **Open:** dnf; an apt state for a server that is not connected (the hub keeps none); an automatic apt apply inside the window.
- **Not verified on a real machine:** the helper and its units on Ubuntu and Debian, the real output of apt on a server with pending updates, a failing upgrade, `needrestart` behaviour. A `[Test]` issue is to be opened for each system.
