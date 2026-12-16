# Dashboard: move a card earlier or later (#875)

- **Status:** decided
- **Issues:** #875 (follows [#819](../design-system/0819-dashboard-as-v4-bento-cards-picker-no-drag.md))
- **Date:** 2026-12-16
- **Principles:** UX-5, UX-6, UX-4, UX-3, UX-1, ARCH-9

V4 has no drag and no resize, and #873 removed them with the grid library, so the order of the cards could only be changed by removing and adding a widget. The maintainer decided that the dashboard gets a keyboard-reachable way to move a card, saved in the layout. Drag and resize stay out.

- **Two buttons in the head of each card, no drag.** *Move <widget> earlier* and *Move <widget> later*, shown only to those with `layout.edit` (UX-3). This is a divergence from V4, which draws no such control; it is written down here with its reason (UX-5): every action must be reachable by keyboard and touch, never only by drag (UX-6), and the cards of a narrow screen are one column in which the order is the whole layout.
- **One component, one variant.** The buttons are the `action` variant of `Button`, inside `BentoCard` through its new `move` prop; the texts come as props and from the English and Italian catalogs (UX-4, UX-1). No new component and no inline style.
- **The order is still `orderOf`.** `moveWidget` swaps the `x` and `y` of the card and its neighbour in reading order, so the stored layout (`/api/layout`, version 1) does not change and an older dashboard reads it. The layout stays on the hub, as before (ARCH-9): this adds no browser-side setting.
- **Focus and announcement.** The label names the card. After a move the focus stays on the button that was used, or passes to the other one when the card reached an end and that button is now disabled; a polite live region says *<widget> moved to position N of M*.
- **Not verified in a real browser** (jsdom tests only): the look of the buttons in the card head, and the focus after the grid is reordered, are in the verification lists ([verified-systems.md](../../../verified-systems.md)).
