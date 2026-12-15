# Regulus Desktop: a privileged desktop client (#265)

- **Status:** partly superseded
- **Superseded by:** [the Companion repository decision](2026-12-15-companion-repository-and-client-apps.md), for the repository (2026-12-15)
- **Issues:** #265
- **Date:** 2026-12-14
- **Principles:** SEC-3, SEC-4, ARCH-6
- **Contradicts:** ARCH-1, which says plugins are the only separately shipped programs, while Regulus Desktop is shipped on its own (#1058)
- **Recorded from:** the maintainer's decision in a comment on #265 (2026-12-14), "approved with modifications". Nothing is implemented.

- **Stack:** .NET MAUI with a WebView, to keep the React dashboard interface, plus a local backend. The proposal was a light wrapper with Tauri; the maintainer changed it to .NET MAUI.
- **What only the desktop does in the first version:** a local terminal and a file browser towards nodes; guided backup and restore with access to the local file system; native desktop notifications and local certificate management. *Deferred:* an offline browsing mode.
- **Same identity and protocol as Regulus Access** (#154, #156): the same mTLS model with a device identity, and the same `AccessService` where possible.
