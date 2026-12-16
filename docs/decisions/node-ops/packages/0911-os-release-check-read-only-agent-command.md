# The node window asks the node for a newer release of its distribution, read-only (#911)

- **Status:** decided
- **Issues:** #911, #870
- **Date:** 2026-12-16
- **Principles:** UPD-8, UPD-2, UPD-4, ARCH-3, ARCH-4, ARCH-8, ENG-3, ENG-6, ENG-1

The issue asked the card *Operating system* of the node window to say whether a newer release of the distribution exists. The data did not exist in the hub, and three sources were put to the maintainer: the node's `distro-info-data`, `do-release-upgrade -c`, or the hub fetching the release metadata. **The maintainer chose `do-release-upgrade -c`, run by the agent** (chat, 2026-12-16).

- **A new agent command, not a hub call.** `Command.os_release_check` (21) and `Heartbeat.os_release` (9) are add-only (UPD-2, UPD-4). The agent reports in every heartbeat whether the machine has the tool; the hub sends the command only to an agent that reported it; an older agent shows *not reported*, never "no newer release".
- **Read-only, fixed, bounded.** The command has no argument and the agent runs `do-release-upgrade -c` and nothing else (ARCH-4). The check has a 60-second limit, its output is capped at 16 KiB, the hub waits 90 seconds and allows one check per node at a time, and the reason shown for a failure is a single line cut to 200 characters (ENG-6). The result is never installed: the card says that Regulus does not upgrade the release (UPD-8; the decision of [system packages](0451-system-packages-apt-observe-then-three-fixed-operations.md)).
- **No root, no root helper.** The tool reads the distribution's metadata and needs no privilege, so the one unified root helper (ARCH-3) is not involved and `internal/hostsync` has nothing to add: the command and the report are in the executable that an update from the dashboard replaces, and the agent's unit is not loosened. The cache of the tool goes to the agent's data directory.
- **The text, not the exit status, is the answer.** The exit status of `do-release-upgrade -c` differs between versions; `No new release found.` and `New release '<name>' available.` are what is read, and any other text is a failed check that shows its last line. What counts as newer (LTS only, any release) is what the tool says under the node's own `/etc/update-manager/release-upgrades`: Regulus does not decide it for the node (ARCH-8, use the system's tools).
- **Not Ubuntu.** A machine without `do-release-upgrade` reports `supported: false` and the card says nothing can be looked for there. Debian has no equivalent tool, and none is written (ARCH-8).
- **One button.** *Check updates* does both reads at once (the package lists, as before, and the release). `nodes.updates.system.run` and `.soon` are gone from the catalogs (#870), and the new texts are in both languages.
- **Not verified.** What was tested is the parsing of the tool's texts, the agent, the hub and the card with fakes. That the tool runs inside the agent's sandbox on a real Ubuntu node is not seen (ENG-1); it is a `[Test]` issue and a line in [Verified systems](../../../verified-systems.md).
