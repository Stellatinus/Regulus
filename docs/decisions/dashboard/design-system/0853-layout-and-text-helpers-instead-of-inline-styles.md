# Layout and text helpers instead of inline styles; Panel is a variant of Card (#853)

- **Status:** decided
- **Issues:** #853, #825
- **Date:** 2026-12-15
- **Principles:** UX-4, UX-5, UX-6, ECO-1

What was left after the big components (#848 to #852) was one-off: 13 `.panel`, 19 `.note`, one `.callout`, 82 inline styles (a gap, a width, a margin on a wrapper) and one raw `<button>`. They are now components, so the interface stays coherent and the number of components small (UX-4).

- **`Card` gets `variant="panel"`, not a new `Panel`.** The issue said to prefer a variant; the bordered group of a page (`.panel`) takes a `title` (a heading of level 2 or 3), `actions` at the right of it (the `.panel-head` with the + of a list), `role` and `aria-label`.
- **`Notice` gets `note` and `callout`** next to `box`, `card` and `banner`; both keep the role of the kind (error: alert, the others: status), so what a screen reader announces does not change.
- **`Row`, `Stack` and `Text`** (`components/Layout.tsx`, `styles/utilities.css`) replace the inline `display: flex; gap`, `margin`, `font-size` and `color`. The sizes are four (11, 12, 13 and 14 px): the odd ones of the old inline styles (10.5, 11.5, 12.5, 13.5) moved to the nearest, within the 1 to 2 px that the epic accepts. The tones are the tokens (ink, muted, faint, ok, warn, crit). Not every `className="muted"` and `className="mono"` was rewritten: the issue's "done" is no inline style, no `.panel`, `.note`, `.callout`, and no raw `<button>` outside `components/`.
- **`Button variant="bare"`** is the documented variant for the stretched button of a clickable card (#618), instead of a raw tag.
- **What may stay inline** is a value computed at run time (a chart colour, a position, a percentage, a colour that comes from data). It carries a comment above it with the word `computed` and why; #861 turns that into a test.
- **A page-specific look** that is not generic (the height of one button, a section label colour, a progress bar colour) is a named class in the CSS of its feature, with tokens.

**Not verified in a browser:** the look was kept within the values of the inline styles it replaced, and the tests pass, but nobody compared screenshots (the method of #847 needs a hub with data).
