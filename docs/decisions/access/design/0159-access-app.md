# Regulus Access: the app, its repository and its distribution (#159)

- **Status:** partly superseded
- **Superseded by:** [the Companion repository decision](2026-12-15-companion-repository-and-client-apps.md), for the repository and the platforms (2026-12-15)
- **Issues:** #159, #152
- **Date:** 2026-12-14
- **Principles:** SEC-8, UPD-9, ECO-1
- **Contradicts:** ARCH-1, which says plugins are the only separately shipped programs, while the Access app is shipped on its own (#1058)
- **Recorded from:** the maintainer's decision in a comment on #159 (2026-12-14). Nothing is implemented.

The proposal of #159 was approved.

- **Stack:** native Kotlin, Jetpack Compose and gRPC over OkHttp.
- **Repository:** a dedicated repository, `Stellatinus/Regulus-Access`. GOV-1 names four repositories and not this one.
- **Distribution:** a signed APK on GitHub Releases, with the update verified in the app (SEC-8). *Deferred:* F-Droid and the Google Play Store.
- From the 2026-11-13 comment on #159: the app keeps the ordered address list (local hub, optional overlay, access gateway; #155, #162), shows which path it uses, and uses the **installed** Tailscale or WireGuard app when an overlay is wanted instead of embedding an overlay client in the first version.
