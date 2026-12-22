# Updates: moving the update helper into the unified root helper (#1013)

- **Status:** decided
- **Issues:** #1013, #60
- **Date:** 2026-12-22
- **Principles:** ARCH-3, ARCH-4, UPD-1, UPD-3, UPD-4, ENG-1

## What was decided

The update helper operations (`update.apply`, `update.recover`, `update.host-repair`) are now registered in the unified Go root helper (`internal/roothelper`, `regulus root-helper`, activated by `regulus-helper.socket` / `regulus-helper.service`), with `SO_PEERCRED` verification on every connection (ARCH-3, ARCH-4).

- **Closed, fixed-argument operations:** callers send only the operation name, target version (`req.ID`), role (`hub` or `agent`), and repair item IDs; the helper chooses data directories, unit names, policy file, and binary paths from its own root-owned flags/defaults and re-verifies the staged release and Sigstore signature itself (ARCH-4).
- **Frozen update contract and backward compatibility (UPD-3, UPD-4):**
  - When `regulus-helper.socket` is present, the hub and agent call `update.apply` / `update.host-repair` over the Unix socket.
  - When the socket is not yet present (an older installation before `host-sync` runs), callers fall back to `request.json` (`regulus-update.path` / `regulus-agent-update.path`).
  - `regulus update-apply`, `regulus-update.path`, and `pending.json` handling remain intact so an older agent or helper can always be updated and interrupted updates from an older helper are still settled.
- **Existing installations (UPD-1):** `regulus host-sync` installs and enables `regulus-helper.socket` alongside `regulus-helper.service` idempotently on both hubs and agents.

## What is not verified

- Real systemd socket activation (`LISTEN_FDS`) and `SO_PEERCRED` between the `regulus` user and `regulus-helper.service` on a live Linux host (ENG-1; tracked in `[Test]` issue).
