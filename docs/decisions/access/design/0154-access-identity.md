# Regulus Access: identity of a device (#154)

- **Status:** decided
- **Issues:** #154, #152
- **Date:** 2026-12-14
- **Principles:** SEC-3, SEC-7, NODE-6
- **Recorded from:** the maintainer's decision in a comment on #154 (2026-12-14). Nothing is implemented.

The proposal of #154 was approved.

- **Identity:** a key in the Android Keystore and an mTLS certificate from the hub's CA. Passkeys (#50) stay for the web login only.
- **Lifetime:** short-lived certificates (hours or a few days), renewed automatically by the hub, with a revocation check.
- **Phones without secure hardware** (no StrongBox or TEE): enrollment is allowed with an explicit warning, and high-risk actions are disabled on them. The warning has to meet SEC-7 (an explicit acceptance, never a default).
- **Who checks the certificate:** the hub, with the registry and the revocation state it already has; nodes do not verify phone certificates in the first version. The redundant hub must hold the Access device registry and the revocation list (#106; NODE-6). The gateway forwards encrypted bytes and never sees the certificate exchange ([gateway](0161-access-gateway.md)).
- Unchanged from the issue: QR enrollment, the handling of a lost phone and the threat model, which starts from the certificate kinds of [#316](../../security/pki/0316-certificate-kinds-every-certificate-hub-ca-says-what.md).
