# Console: network reachability and following the log (#369)

- **Status:** decided
- **Issues:** #369
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #999
- **Moved from:** `docs/decisions.md`, "Console: network reachability and following the log (#369)" (#990)

- **Reachability is checked as far as the hub's machine can.** A program on the server cannot prove that another host gets through a firewall or a router. The *Network access* check therefore tests what is local (the hub listens on more than loopback and answers on each LAN address of the machine) and says plainly that the firewall is not checked, with the URL to open from another host. A check from another host would need a second machine and stays a manual step.
- **The log is followed, with the reload as the fallback.** The Logs tab runs `journalctl -f` while it is open and stops it on leaving; if it cannot start or ends, the old reload every two seconds applies, so nothing is lost on systems where it fails. Logs without journald are #375: the hub has no log file setting, which is a design question of its own.
- Creating the first administrator from the terminal and the background-colour delay were done in the first part of #369 (`regulus hub create-admin`, `COLORFGBG` and `REGULUS_BACKGROUND`).
