# Web UI: components first (2026-12-08)

- **Status:** decided
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-12-08
- **Principles:** UX-4, ENG-7
- **Moved from:** `docs/decisions.md`, "Web UI: components first (2026-12-08)" (#990)

The maintainer asked that, from now on, the dashboard is built from components (epic #825). The rule is UX-4; it also stands in `AGENTS.md` and `docs/design-system.md`. What this decision adds to it:

- **Each single piece of a screen is a component too**, not only what repeats. Components are imported from `./components`.
- **Variants, not copies.** A repeated element (a button, a card, a pill, a notice) has a `variant`/`tone` prop, never `Button1`, `Button2`... or a copy per page. The aim is fewer components and a more coherent interface.
- **Redrawing needs a strict need.** Something that already exists is redrawn in another look or style only for a strict need, which the pull request states. A missing variant is added to the component.
- **Why not a library:** unchanged from the earlier decision ("No component library"): the look is V4's and a library would bring its own. The components are small and ours.
- **Who it binds:** every pull request and every agent or subagent; briefs for subagents carry the rule.
- **Leftover exceptions (#889):** the step-up stays a native `<dialog>` in its own top layer (#425), now the `NativeDialog` component, while the Store detail uses `Modal`; `nodes/general/Specs.tsx` keeps `.specs-panel` for V4's coloured value rows; `nodes/general/ConnectionNotice.tsx` keeps `.offline-banner` for V4's multi-paragraph offline/revoked banner with `UninstallCommand`; and `live/store.ts` stays one cohesive store class.
- **Enforced by the tools (#861):** ESLint rules (`dashboard/eslint-components-first.js`) refuse, outside `components/`, the elements and class names a component owns, and an inline style with no comment; tests keep the component list in `components/README.md` and `docs/design-system.md` complete. ESLint rather than one more regular expression: it points at the line in the editor. The earlier regex guard stays.
- **One ordered list of stylesheets (#860):** each stylesheet sits next to what uses it and `styles/index.css` orders them all. Chosen over CSS `@layer`, which would have changed how the existing rules win over each other; with the list, moving the files changed nothing in the built CSS.
