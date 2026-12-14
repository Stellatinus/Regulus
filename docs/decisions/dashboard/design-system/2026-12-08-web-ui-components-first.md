# Web UI: components first (2026-12-08)

- **Status:** decided
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-12-08
- **Principles:** to be filled in by #1002
- **Moved from:** `docs/decisions.md`, "Web UI: components first (2026-12-08)" (#990)

The maintainer asked that, from now on, the dashboard is built from components (epic #825). The rule, which also stands in `AGENTS.md` and `docs/design-system.md`:

- **Whatever repeats is a component, and so is each single piece of a screen.** They live in `dashboard/src/components/` and are imported from `./components`.
- **One component, many variants.** A repeated element (a button, a card, a pill, a notice) is one component with a `variant`/`tone` prop, never `Button1`, `Button2`... or a copy per page. The aim is fewer components and a more coherent interface.
- **Use what exists; add, do not rewrite.** A new piece extends the set. It does not redraw, in another look or style, something that already exists, unless there is a strict need, which the pull request states. A missing variant is added to the component.
- **Why not a library:** unchanged from the earlier decision ("No component library"): the look is V4's and a library would bring its own. The components are small and ours.
- **Who it binds:** every pull request and every agent or subagent; briefs for subagents carry the rule.
