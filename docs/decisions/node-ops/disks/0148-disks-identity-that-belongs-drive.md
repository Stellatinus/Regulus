# Disks: an identity that belongs to the drive (#148)

- **Status:** decided
- **Issues:** #148
- **Date:** 2026-11-28 (first in git history)
- **Principles:** NODE-3, UPD-2, UPD-5, SEC-1, ENG-1
- **Moved from:** `docs/decisions.md`, "Disks: an identity that belongs to the drive (#148)" (#990)

A disk has no MAC address, so the identity key is the best identifier the drive reports: WWN, EUI-64 or NGUID, then model plus serial; the kind is stored with the key. Device names, UUIDs and the hostname are never used. **The agent sends raw identifiers and the hub decides the key** (`internal/diskid`), so a better rule needs no new agent. A disk with no reliable identifier (no serial, a filler serial, a hypervisor's disk without a WWN, a USB enclosure without one) is *not identifiable* and is tracked per server and slot, rather than given a key that could join two different disks; duplicates within one report are flagged, and both lose their key. The field is added to `MetricsReport` in protocol 1 with its own `disk_identity_version`, without a protocol bump. A new permission, `inventory.read`, guards the serial numbers (`admin` and `operator`; not `viewer`); the operator has it because the role works with the servers, which is open to change. The migration only adds tables and declares `reader-min` (#247). **Not decided or not done:** cross-server duplicates (two servers reporting one disk at once are moves back and forth), the dashboard (there is no inventory page, #62; done since: the Disks page, `dashboard/src/DisksPage.tsx`, lists the disks with this key, and #62 built the server inventory), the event log (#150), and whether a hypervisor disk with an explicit serial should be identifiable. Not verified on a real disk.
