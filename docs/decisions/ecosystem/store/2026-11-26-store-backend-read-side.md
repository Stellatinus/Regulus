# The store backend, read side (2026-11-26)

- **Status:** partly superseded
- **Superseded by:** [The store backend, install, update and remove (2026-11-26)](2026-11-26-store-backend-install-update-remove.md): installing is built (the 501 answer is gone), and `source.json` records which source a plugin came from, in place of "the first source in the list"
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-26
- **Principles:** SEC-8, SEC-1, UX-3, ENG-1
- **Moved from:** `docs/decisions.md`, "The store backend, read side (2026-11-26)" (#990)

`internal/store` reads the signed index of each source and `GET /api/store` serves it; **installing is not built** (`POST /api/store/plugins/{id}/install` answers 501) because it needs the root helper. Choices made, open to correction:

- **A new permission, `plugins.manage`**, for the store (see it, and later install, update, remove). `admin` has it as it has every permission; `operator` and `viewer` do not, because a plugin is code that runs on the servers. Rejected: `servers.read` (as `GET /api/plugins` uses), which would show every viewer what can be installed and, later, let them install it.
- **An index is offered only when verified.** The real verifier is the core's Sigstore code (`update.SigstoreVerifier`) with the source's identity in place of the release workflow's; the official identity is `publish-index.yml` at `refs/heads/main` of Stellatinus/Regulus-Plugins, built in. A `custom` source must pin its signer in `plugin_sources`, or the hub refuses to start. The bundle is read from the index address plus `.sigstore.json`. Applies SEC-8.
- **Expired and older indexes are refused**; the last good index is kept and offered while it has not expired (with the source shown as `error`), so a source that is down for a day does not empty the store. A source whose index expired offers nothing.
- **Channel**: a source follows its own channel or the hub's update channel; versions the channel does not offer are left out, so a plugin with only alphas shows only on `alpha`. **Yanked** versions are listed (`yanked: true`, never `latest`, never compatible) so the page can say why.
- **The same plugin id in two sources**: both are listed, with their `source`; the installed version is shown on the first source in the list that offers the id (the official one) until the installer records which source a plugin came from.
- **The official index address** is `https://stellatinus.github.io/Regulus-Plugins/index.json` (GitHub Pages). It was published on 2026-11-26 (an empty index, signed by `publish-index.yml` at `refs/heads/main`) and a real hub (v0.4.1-alpha.1) fetched it, verified the signature and showed the official source as verified with no plugin. Just after the first deploy GitHub's CDN kept answering 404 for a few minutes, so a hub that asked then showed `error`; a restart some minutes later was enough. An index that lists a plugin has not been read yet.

Verified since (2026-11-26): the signature check and the fetch against GitHub Pages, with a real signed index that lists no plugin. Not verified: an index that lists a plugin, and the whole route on an installed hub.
