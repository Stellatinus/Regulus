# Regulus Access: scope and permissions (#153)

- **Status:** decided
- **Issues:** #153, #152
- **Date:** 2026-12-14
- **Principles:** SEC-5, SEC-4, SEC-3
- **Recorded from:** the maintainer's decision in a comment on #153 (2026-12-14). Nothing is implemented.

The proposal of #153 was approved. The phone talks to the hub only ([direction](../direction/0152-regulus-access-direction-not-final-epic.md)), so the capability table of #153 is a table of **hub actions** allowed for an Access device.

- **An Access device is bound to a user.** It inherits the user's role and may only have narrower scopes (applies SEC-5).
- **Biometric step-up on Access** (applies SEC-4) for: forcing a failover and promoting or demoting nodes; revoking agents or other Access devices; approving or rejecting pending privileged actions. These can be disabled from the web. *Not selected:* restarting a service or starting a node update.
- **No lighter step-up on the local network:** the same security rules apply at home and away (applies SEC-3).
- What the phone may do through the redundant hub after a failover is #158 ([Without the hub](0158-access-without-hub.md)).
