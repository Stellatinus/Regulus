# The plugin store: the client here, the catalog there (2026-11-25, proposed)

- **Status:** partly done
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-25
- **Principles:** ECO-1, SEC-8, SEC-10, UPD-8, UPD-9, ECO-4, UX-3
- **Contradicts:** ARCH-3: the client installs "as root through the update helper"; it was built with a helper of its own, `regulus plugin-apply` ([The store backend, install, update and remove (2026-11-26)](2026-11-26-store-backend-install-update-remove.md)), not the one root helper (being rewritten in #1010)
- **Moved from:** `docs/decisions.md`, "The plugin store: the client here, the catalog there (2026-11-25, proposed)" (#990)

The maintainer's decision: **regulus-plugins holds only plugins** (source, CI, releases, and the CI that writes and signs the official index), and **the store lives in Regulus**: the Store page, the index reader, installation, updates, requirements, and the list of sources. This refines the decision above, which put "the store" in regulus-plugins without separating the code that *uses* a catalog from the catalog. The reasons of the decision above still hold for the catalog; the client has to be here because it is core code (it installs software as root through the update helper, it is part of the hub's trust) and must work with **any** source, so that a person can publish their own plugins with the same layout and give their address to a hub (regulus-plugins#3). The official catalog is a source like the others, only built in and trusted by a pinned signing identity.

Choices made in the design ([plugins/store.md](../../../plugins/store.md)), all open to the maintainer's correction, **none implemented**:

- **Pushing is not publishing.** Only a tag `plugin/<id>/v<version>` publishes; a plugin with no tag is in no index.
- **No `dev` channel; a development repository instead (the maintainer, 2026-11-25).** Internal builds live in a second repository with the same layout and its own signed index (`regulus-plugins-dev`, proposed name), added as a `custom` source in the maintainer's own hub configuration; a plugin that is ready is moved to regulus-plugins. This removes any special case from the index format and the client, at the cost of one copy of history on promotion and of a second signing identity to protect. A plugin remembers the source it came from, and the same id from another source is installed only if the administrator changes the source on purpose. A directory with no tag is in no index.
- **Channel comes from the version**, as for the core; a hub follows a channel per source with a per-plugin override, capped by the root policy.
- **One signed index per source**, served as a static file (not through GitHub's API, which would count against the rate limit of #213), signed like `latest.json` (#263) with `issued_at` and `expires`, carrying compatibility, requirements, permissions and checksums so a decision never needs the download.
- **Requirements are plugin capabilities** (`provides: [mail.send@1]`, `needs: [{capability: mail.send@1}]`), not plugin names (the glossary's *capability (of a plugin)*, [Capabilities](../../../plugins/capabilities.md); not the capability of a node, NODE-3), so any plugin that sends mail satisfies a need for mail. Removing or updating a provider that others need is blocked; a plugin with unmet needs is not started.
- **`audience` (`admin` by default, or `everyone`) and `kind` (`manager`, `integration`, `feature`)** in the manifest. `audience` is a hint for the dashboard; applies SEC-10.
- **Automatic updates are narrower than "newer"** (UPD-8): never a new major version, never more permissions than the administrator approved, never with an unmet need.
- **A yanked version stays downloadable**, so rollbacks and pinned hubs keep working (UPD-9, the lesson of #439).
- **A plugin outside this repository could not be built**: the SDK was `internal/plugin/sdk`. It is now the public module `github.com/Stellatinus/Regulus/sdk` (#463; see "The plugin SDK is a module of its own").
- **An Admin view and a Standard view of the dashboard** are a separate feature, derived from roles and permissions, not a second kind of account; it needs its own design issue. UX-3 now says what each person sees (#1020).

Not verified, and not decided: where the index is hosted, whether the plugin policy is the root policy file or its own, per-entry audience (waits for #21), names of the views, and everything that needs plugins to run under a user of their own before a third-party source is safe.

**Since (checked 2026-12-14):** built: the store client, the index reader and the sources with a pinned identity ([The store backend, read side (2026-11-26)](2026-11-26-store-backend-read-side.md)); install, update and remove ([The store backend, install, update and remove (2026-11-26)](2026-11-26-store-backend-install-update-remove.md)); yanked versions listed, never `latest`; the manifest keys `provides` and `needs` (#464, [Capabilities](../../../plugins/capabilities.md)); the public SDK (#463). Not built: the checks of `needs` (#518), automatic updates, the Admin and Standard views.
