# Regulus Companion: one repository for the client apps (#159, #265, #529)

- **Status:** decided
- **Issues:** #159, #265, #529, #1058, #1175, #1179
- **Date:** 2026-12-15
- **Principles:** SEC-3, SEC-8, SEC-10, UPD-1
- **Contradicts:** ARCH-1 (plugins are the only separately shipped programs), GOV-1 (four repositories are named) and ECO-1 (the satellites hold content), until the maintainer amends them ([#1175](https://github.com/Stellatinus/Regulus/issues/1175)); nothing is built before that (GOV-2)
- **Recorded from:** the maintainer's decision of 2026-12-15, given in the conversation that reviewed the issues labelled `heretic`

This is a decision the maintainer has **already taken**, not a mistake to correct: it needs the principles changed first.

- **One repository for the client apps, Regulus Companion** (the exact name is the maintainer's to confirm). It holds the Android app (Regulus Access, [#159](0159-access-app.md)), iOS, and the desktop client for Windows and macOS (Regulus Desktop, [#265](0265-regulus-desktop.md)). It replaces `Stellatinus/Regulus-Access` of the decision of 2026-12-14.
- **Why a repository of its own.** A companion is **not part of the mesh**: it has no agent, no node role and no mesh logic, and it only lets a person reach nodes through the hub. Its release cycle, toolchain and distribution are not the server's, and it would not make sense to keep the server and the companion in one repository.
- **What does not change.** The hub enforces every rule and refuses on its own (SEC-10); trust is a pin and a purpose (SEC-3); a client verifies its releases against a pinned identity (SEC-8).
- **Installation.** Hub and agent are installed by `install.sh` or the package and updated from Regulus (UPD-1); **Stellatinus Installer does not install or update them**. It installs and updates the **companion apps** ([#529](https://github.com/Stellatinus/Regulus/issues/529) was rescoped). Windows and macOS installers are not signed until the yearly cost is paid; updates are still checked with the project's own key.
- **More repositories** (for example for widgets) were mentioned and are **not decided**. Each one is added to the GOV-1 list when it is.
- **To check:** .NET MAUI has no official Linux target, while #265 lists Linux among the platforms.
- **Who does what.** Creating the repositories is the maintainer's task ([#1179](https://github.com/Stellatinus/Regulus/issues/1179), milestone M8), after the principles are amended.
