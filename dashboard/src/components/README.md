# components

Shared pieces of the dashboard. **Rule: whatever repeats is a component here, and so is each single piece of a screen. One component with variants (a `Button` with a `variant`), never `Button1`, `Button2`. Use what exists; add to it, do not redraw it in another style without a strict need.** See `docs/design-system.md`, "Components".

Import from `./components` (the `index.ts`). No data fetching and no written-out strings in a component.

| Component | Use |
|---|---|
| `Modal`, `useModal`, `Layer`, `DetailsDialog` | a dialog over the page; the full content of something |
| `ConfirmButton` | a destructive action that asks in place |
| `RowActions` | a table row's actions (a menu on narrow screens) |
| `CopyButton`, `CopyIconButton`, `copyText` | copy a value |
| `PanelBoundary` | keep an error inside one panel |
| `useMediaQuery`, `NARROW` | follow a media query |
| `icons` | the inline icon set |

More come with #827 (card, page header, field, button, pill, notice, choice, tabs).
