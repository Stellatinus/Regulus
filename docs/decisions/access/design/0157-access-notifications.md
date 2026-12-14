# Regulus Access: notifications (#157)

- **Status:** decided
- **Issues:** #157, #152
- **Date:** 2026-12-14
- **Principles:** SEC-4, SEC-13, UX-7
- **Recorded from:** the maintainer's decision in a comment on #157 (2026-12-14). Nothing is implemented.

The proposal of #157 was approved.

- **Delivery:** UnifiedPush with a self-hosted distributor (for example ntfy) on the access gateway; no trusted third party (SEC-13).
- **Approvals from a notification:** low-risk actions only; a high-risk action always opens the app with biometric authentication (SEC-4, UX-7).
- **Events of the first version** (all four offered were chosen): node status (offline, online), failover and split detection; pending approval or promotion requests; failed updates and expiring certificates; sign-in or enrollment of a new device.
- The hub as a relay for notifications is the direction of 2026-12-04 in [notifications.md](../../../notifications.md#the-relay-and-ntfy-724-direction-of-2026-12-04).
