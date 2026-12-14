# The store reads the apps index (2026-12-06, #774)

- **Status:** partly superseded
- **Superseded by:** [Apps: lifecycle fixes, helper re-verification, updates with rollback, and fleet Store status](../apps/0805-apps-lifecycle-fixes-helper-re-verification-updates-with.md): the apps helper now verifies the signed index, its freshness and the package again (#807), updates of an app from the store are built (#805), and the Store installs on any connected server (#892)
- **Issues:** #774
- **Date:** 2026-12-06
- **Principles:** SEC-8, ARCH-4, ECO-1, SEC-4, UPD-4
- **Moved from:** `docs/decisions.md`, "The store reads the apps index (2026-12-06, #774)" (#990)

The store client read plugin indexes only: an apps index, which has the same envelope and the key `apps`, was accepted and gave zero plugins, so the Store page could never show an app. The client now has a second kind of source.

- **One `Service`, two kinds of source.** `Options.AppSources` (the hub sets `DefaultAppSources()`) are read like `Sources` (same fetch, same Sigstore check, same freshness and rollback rules) and parsed as an apps index. `GET /api/store` keeps `sources` and `plugins` and adds `apps`; each source has a `type`. A hub or dashboard older than this change ignores the new key (UPD-4).
- **The apps source has its own pinned identity.** `appsSigner` names `publish-index.yml` of Regulus-Apps at `refs/heads/main`. The plugin repository's identity is not good for it, and the other way round (tested). The name `regulus-apps` is reserved: a `plugin_sources` entry cannot take it.
- **Install is `POST /api/store/apps/{id}/install` and needs `apps.manage` and a recent proof of the password**, the permission of the Apps page (an app is not a plugin). The hub downloads the package, checks its size and SHA-256 against the signed index, reads `<id>/app.yaml` out of the archive (nothing else is unpacked) and passes it to `apps.Service.InstallCatalog`, which parses it as an **official** manifest (images by digest, no host path, ECO-3; stricter than the administrator's own file) and sends it to the helper, which parses it again. Unlike the plugin helper, the apps helper does **not** verify the signed index or the package again: it trusts the manifest the hub gives it, as it does for a custom file. This is the same trust as before (the hub's user can already ask the apps helper to run any validated manifest), but it means the signature is checked by the hub only. Re-verifying in the helper is open.
- **The node is the Apps page's.** The route takes `node` like the other apps routes, so an app can be installed on a remote server; the Store page installs on the hub's own machine for now.
- **Not decided here:** the layout of the Store page for apps, plugins and automations together (#793), updates of an app from the store, other sources of apps (#620).

Not verified: a real signed apps index (the Pages of Regulus-Apps were off), and an install on a real Docker host. A test reads an index made by `appctl index` and the real package of the ntfy draft (`internal/store/testdata/apps/`).
