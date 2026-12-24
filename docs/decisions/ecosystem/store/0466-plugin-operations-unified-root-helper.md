# Plugin operations on the unified root helper (#466)

- **Status:** partly done
- **Issues:** #466, #1010
- **Date:** 2026-12-24
- **Principles:** ARCH-3, ARCH-4, ARCH-6, SEC-8, UPD-1, ENG-1
- **Contradicts:** ARCH-3: `regulus plugin-apply` and its units are still there beside the one root helper, for installations without its socket (#1010)

`plugin.install`, `plugin.remove`, `plugin.repair` and `plugin.rollback` are named operations of `regulus root-helper`. They run the same `store.Applier` as `plugin-apply` ([The store backend, install, update and remove](2026-11-26-store-backend-install-update-remove.md)).

- **The request names a plugin, a version and a source.** Directories and the signer of a custom source are read by the helper from `config.yaml` and `regulus.env`, with the precedence the hub's service has, on every request. Both files must belong to root and be writable by nobody else. **Rejected:** flags and `host-sync` drop-ins for `regulus-helper.service`, which would be a second copy of the configuration (ARCH-6).
- **One Applier per request, under the lock** that `plugin-apply` and the core's update take. A request that waits more than 90 seconds for it is refused as busy, because the hub stops waiting after two minutes.
- **Modes are set explicitly.** The helper's unit has `UMask=0077` and a umask is process-wide, so the Applier gives every directory it creates the mode 0755 itself.
- **Existing installations (UPD-1):** the unit does not change; where the socket is not there the hub uses `request.json` as before.

Not verified: none of this has run under systemd or as root (ENG-1). Not done: removing the old helper (#1010), progress of the helper's steps on this path, and a `[Test]` issue.
