# A search assistant in the Store: find it, or get the issue written for the right repository (#802)

- **Status:** proposed
- **Issues:** #802, #63, #798
- **Date:** 2026-12-15
- **Principles:** ECO-7, SEC-13, SEC-1, SEC-10, SEC-11, SEC-12, ENG-3, ENG-6, UX-1, UX-3, UPD-1, UPD-2

A future part of AI Support (#63): next to the Store's search bar, an assistant that says whether what the person describes exists, offers the nearest entries, or writes the issue for the right repository (plugin, app or automation). The whole design is in [`docs/plugins/store.md`](../../../plugins/store.md#a-search-assistant-in-the-store-802-design-future); this file records the choices.

- **It never installs or runs anything** and its output has a closed shape with no action in it (ECO-7); installing is the card's own button.
- **Nothing leaves without the approval step** that shows the exact text and the provider (ECO-7, SEC-13). The ordinary search runs first and needs no model.
- **It sees the public catalogue only**, as bounded index text (ENG-6), unless the person allows more; never the nodes by default.
- **The provider is the one the administrator configured in AI Support**, called from the hub, never from the browser; **no key of the maintainer and no default provider** (SEC-13). Locked, with a reason, for administrators when none exists (UX-3).
- **The kind is proposed by stated rules and the person's choice wins.** Plugin only as a request (plugins are code, written outside Regulus); app and automation may be built here first and then proposed (#797, #476, #798).
- **The issue is a draft the person edits and submits** with their own account; Regulus sends nothing; what was stripped is listed first. Regulus-Apps has the form; Regulus-Plugins and Regulus-Automations need one each.
- **Audit records what was done, never the sentence or the model's text** (SEC-12), which differs from the list in #63: the maintainer is asked to confirm.
- **Rejected:** a model called from the browser (SEC-13); a hosted default provider of the project; letting the assistant press Install; sending the person's node list to find a match.
- **Not decided here (with #63):** the default place of the model, the bound of the index text, the permission's name.
