# Updates: bring changed systemd units with the update (#1052)

- **Status:** decided
- **Issues:** #644, #1052, #254, #1356, #1357
- **Date:** 2026-12-27
- **Principles:** UPD-1, UPD-6, ARCH-3, ARCH-4, ENG-5

## Context

Previously ([0254](0254-updates-what-update-leaves-behind-shown-not-rewritten.md)), `regulus host-sync` added missing units but refused to rewrite existing units that a release changed, instead showing them on the Updates page with `install.sh --version <version>`. That contradicted **UPD-1** ("after the first installation everything is updated from Regulus").

## Decision (approved 2026-12-27)

`regulus host-sync` (running as root after an update) brings changed systemd units automatically, without overriding administrator edits (**UPD-6**):

1. **Ownership marker:** Units written or updated by `host-sync` in `/etc/systemd/system` carry a header comment marker (for example `# Managed by regulus host-sync; do not edit — override via drop-in or remove this line to keep local edits`) plus a recorded hash of the unit text written by Regulus.
2. **When `host-sync` updates a unit:**
   - If `/etc/systemd/system/<unit>` does not exist, or exists with the marker and an unmodified hash matching a Regulus-written unit, `host-sync` writes the new unit from `packaging.Units` and runs `systemctl daemon-reload` (and `try-restart` only if the unit is active and not `regulus.service` itself during self-update).
   - If `/etc/systemd/system/<unit>` exists **without** the marker, or its content hash differs from what Regulus wrote (administrator edit), `host-sync` refuses to overwrite it (**UPD-6**) and keeps reporting it as administrator-managed. The manual refresh command (`install.sh --version <version>`) shown on the Updates page remains **only** for these administrator-modified units (plus installations before `host-sync` unit management), with a diff warning so the administrator can merge changes intentionally.
3. **Package script cleanup:** On a subsequent `apt upgrade` / package install, `packaging/scripts/postinstall.sh` removes `/etc/systemd/system/<unit>` copies that still carry the `host-sync` marker (and unmodified hash) so the package's `/usr/lib/systemd/system/<unit>` takes over cleanly without shadowing future package upgrades.
4. **Rollback with `regulus.previous`:** Before replacing `/usr/bin/regulus`, the update helper snapshots any `/etc/systemd/system/<unit>` files it is about to change (or records their pre-update state in `/var/lib/regulus-update`) so a rollback that restores `regulus.previous` also restores the previous unit state (**ENG-5**).

## Follow-up

Implementation and verification issues:
- #1356: `host-sync` unit marker, hash check, and safe unit updates + refusal path for admin-edited units
- #1357: root helper unit snapshot/rollback alongside `regulus.previous` and `postinstall.sh` cleanup of `host-sync`-managed unit copies
- #1401: `[Test]` real package installation updated from the dashboard across a release that changes a systemd unit
