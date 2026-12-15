# A page of a plugin that is not a tab of a node: fleet-wide pages inside Services (#719, answers #560)

- **Status:** decided (design only: nothing here is built)
- **Issues:** #719, #560, #21, #261, #520, #315
- **Date:** 2026-12-15 (the maintainer approved the proposal on 2026-12-14)
- **Principles:** ECO-2, ECO-4, SEC-10, SEC-11, UX-1, UX-3, UX-4, UX-6, ARCH-6

Several planned plugins are about the whole fleet, not one node (Uptime Monitor, Fleet Reports, Energy and Cost, Advanced Metrics, Network Exposure). Today a plugin can add only a tab of the node window (`components.ui.node_tab`).

## What the maintainer decided

Fleet-wide plugin pages are opened **from Services, as a list of plugin pages**. There is **no plugin item in the dock** and no plugin section on the Dashboard. The remaining points of the proposal were approved as written.

## The design

- **A new UI component, `components.ui.page`.** A plugin may declare, next to `node_tab`, one or more pages: an `id`, a **title in English and Italian** (UX-1), an icon taken from **a fixed set of names the dashboard draws** (never markup from the plugin) and the module that draws it. The parser rejects unknown keys, so an older Regulus refuses a plugin that declares a page, with the key in the message ([manifest](../../../plugins/manifest.md)).
- **Where it is reached.** *Services*, in a section **Plugin pages** that lists the pages of the plugins that are installed and running. A page is opened at its own route (`#/services/pages/<plugin>/<page>`), so a link and the back button work. The dock keeps its sections: **#560 is answered, no.** A plugin cannot put itself anywhere else, and the *Show in the dock* switch and the "at most two items" rule of the design that waited for #560 are not built.
- **The same sandbox as the tab (SEC-11).** The page runs in the frame of #315: `sandbox="allow-scripts"` without `allow-same-origin`, no cookie, no storage, no network, `postMessage` only, the dashboard's content security policy not relaxed. Nothing is exempt, a first-party plugin included.
- **A context with no node.** The `init` message carries `context: {page}` and the viewer's locale and theme instead of `{node}`. A page that needs one node asks for it by the id of a node in its operation's parameters, like any other read.
- **What the page may read.** Only operations of the closed list the core reviews (ECO-2); each new operation is a change of the core. Reads that are not tied to a node are the work of #520 (the general rule of the host side) and #720 is its first case; this decision adds **no operation of its own**. Every call is checked by the hub on its own (SEC-10): the plugin is installed and running, its manifest **requests** the permission, an administrator **approved** it (ECO-4, [#1019](https://github.com/Stellatinus/Regulus/issues/1019)) and the viewer holds the core permission behind the operation: **the narrower of the plugin's and the viewer's wins**, with the same evaluator the API uses (ARCH-6).
- **Who sees the entry (UX-3).** A person whose permissions allow none of a page's operations does not see its entry. An administrator sees every page, also a page of a plugin that is stopped, incompatible or lacks an approval, with the reason and how to fix it.
- **Phone and accessibility (UX-6).** The page takes the full width under 680 px, the frame has a title and a keyboard path in and out, and reduced motion is respected; the theme variables of the tab are the same. A page that does not fit 390 px says so in its own text; the core cannot check it.
- **Components (UX-4).** The list is built from the existing `Card` and `StatusBadge`; the page frame is the one of the tab, with a variant, not a second component.

## Rejected

- A plugin item in the dock (the design of v3.2 and the slot of #560): one plugin that wanted it, not designed; Services lists every plugin anyway.
- A section of the Dashboard for plugin widgets: a different design (#498) and not chosen.
- A page that is not in a frame for a first-party plugin: one mechanism for every plugin.

## Implementation issues

The manifest key and its validator; the Services list and the route with the permission rule; the page context in the frame protocol; a `[Test]` in a real browser with a real installed plugin (the frame has only run against a stand-in server). Opened in the pull request that records this decision.
