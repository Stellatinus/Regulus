# Removing a plugin, and repairing one (#573, 2026-11-29)

- **Status:** decided
- **Issues:** #573
- **Date:** 2026-11-29
- **Principles:** ARCH-4, ECO-5, SEC-4, UPD-1, ENG-4
- **Contradicts:** ARCH-3: the plugin helper is a privileged helper of its own (`regulus-plugin-apply.path`), not the one root helper (being rewritten in #1010)
- **Moved from:** `docs/decisions.md`, "Removing a plugin, and repairing one (#573, 2026-11-29)" (#990)

Found on a real hub: the store showed Disks installed and **Remove** failed with "the hub only accepts JSON requests". The cause was as suspected: the dashboard sent `DELETE /api/store/plugins/{id}` with no body, hence no `Content-Type`, and the route is behind `auth.RequireJSON`. The tests did not see it: their `do` helper always sets the header. Choices made, open to correction:

- **The client sends `{}`; the server keeps the rule.** The removal is made like install and update. `RequireJSON` is the CSRF defence for cookies (a form cannot send that content type without a preflight); a DELETE that is exempt when it has no body would be one more exception to a rule that has none. A test through the real router now sends the four store changes without and with the header, as a browser does (`TestStoreChangesThroughTheRealRouterNeedAJSONBody`), and the dashboard test checks the body and header of the DELETE.
- **"Installed" is read from disk on every call, not cached**, and Check for plugins reads it again; it was stuck only because the removal failed. But a directory the store cannot read as a plugin is *not installed* to the catalogue and used to be *not installed* to Remove too: Remove now acts on whatever is at the plugin's place.
- **Repair is a fourth helper action (`repair`), not a mix of the others.** The hub diagnoses without privilege and shows the findings first; the helper diagnoses again as root (ARCH-4). It fixes what is safe in place (leftovers, a `current` link that points nowhere, a record that names another version, modes) and, only when the package is needed, the hub first downloads and verifies it and then the helper removes what was left and installs it. A plugin put there by hand is never touched, and the helper refuses to remove one even if asked (ECO-5). Design and table of states in [The plugin store](../../../plugins/store.md), "Repair".
- **Existing installations get it with the executable.** It adds no unit, directory or setting: the same `regulus-plugin-apply.path` and helper handle a new `action` value, and an older helper, which does not know `repair`, answers `bad_request` ("unknown action") instead of doing anything.
- **Left out on purpose:** the rework of the store's interface (a separate design issue), a repair of the data directory `plugins-data`, and a repair of plugins on remote agents (plugins are installed on hubs only).

**Not verified on a real machine:** Remove and Repair as root under systemd on a real hub, and the dialog in a real browser; the tests run the helper in-process as an ordinary user.
