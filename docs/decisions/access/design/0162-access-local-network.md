# Regulus Access: the local network at home (#162)

- **Status:** decided
- **Issues:** #162, #152
- **Date:** 2026-12-14
- **Principles:** SEC-3
- **Recorded from:** the maintainer's decision in a comment on #162 (2026-12-14), "approved with modifications". Nothing is implemented.

- **The saved local address is tried first**, with a timeout of 1 to 2 seconds. No mDNS discovery.
- **Only on Wi-Fi networks the user marked as trusted** is the local address tried. That mark only decides which address is tried first: it is a reachability hint and never relaxes a rule, since the same rules apply at home and away ([#153](0153-access-scope-permissions.md); SEC-3, #1022).
- The CA fingerprint is checked on every path ([direction](../direction/0152-regulus-access-direction-not-final-epic.md)).
