# Languages: English built in, the hub downloads the rest (#482)

- **Status:** decided
- **Issues:** #482, #1175
- **Date:** 2026-12-15
- **Principles:** SEC-8, SEC-11, SEC-13, UX-2, ARCH-9, ENG-6, SEC-12
- **Contradicts:** UX-1 (the GUI, console included, is complete in English and Italian in every release), until the maintainer amends it ([#1175](https://github.com/Stellatinus/Regulus/issues/1175)); nothing is built before that (GOV-2)
- **Recorded from:** the maintainer's decision of 2026-12-15 on #482; it replaces the points of the decision of 2026-12-14 that differ

This is a decision the maintainer has **already taken**; it needs UX-1 changed first.

- **English is the only language built in.**
- **The console (TUI) is English only, always.** It has no catalogue and no download. A requirement that a screen exists in English and Italian applies to the web UI only.
- **The web UI language is chosen at onboarding**, when the first account is created. If it is not English, the hub downloads it at once; every other language is added from Settings.
- **The hub downloads, never the browser.** "Downloaded directly by the browser from GitHub or a CDN" (2026-12-14) is withdrawn: the dashboard makes no third-party request (SEC-13) and its CSP stays `default-src 'self'` (SEC-11). The hub fetches the pack, verifies its signature against the pinned identity on the exact bytes it keeps (SEC-8), and serves it from its own origin.
- **Onboarding does not depend on the internet.** If the download fails, onboarding goes on in English and says so (UX-2); the person retries from Settings. An offline hub imports a signed pack by hand.
- **Who may ask.** During onboarding, the session of the setup token. Afterwards, a named permission with an audit entry of the action and not of any text (SEC-12). The size and the number of packs are bounded (ENG-6).
- **Kept from 2026-12-14:** per-key fallback to English; dates and numbers follow the language; right-to-left is deferred.
- **The choice is kept per person on the hub** (ARCH-9, [#1054](https://github.com/Stellatinus/Regulus/issues/1054)), not only in the browser.
