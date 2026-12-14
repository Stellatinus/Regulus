# Web UI: one set of form, badge, table, tab and dialog components (2026-12-09, #848 to #852)

- **Status:** decided
- **Issues:** #848, #852
- **Date:** 2026-12-09
- **Principles:** UX-4, UX-5, UX-6, ENG-1
- **Moved from:** `docs/decisions.md`, "Web UI: one set of form, badge, table, tab and dialog components (2026-12-09, #848 to #852)" (#990)

Epic #825 went on with the pieces that every page repeated (UX-4). What was decided while doing it:

- **Forms** (#848): `Field` ties a label to its control by id (not by wrapping it), and carries `hint`, `error`, `required` and a layout; `Input`, `Select` (options as data or as children), `Textarea`, `Checkbox`, `Radio` and `FormGrid` take their width as a prop (`auto`, `narrow`) so no control has an inline style. The V4 form classes are the one look of every form and live in `styles/base.css`. Every form of the dashboard was migrated; `guard.test.ts` fails on a hand-written `<label>`, `<input>`, `<select>` or `<textarea>` in a page. Consequence: forms now have the V4 look (small uppercase labels, taller controls) everywhere, and a required field shows an asterisk. A label that wrapped more than a control (the Store request rows) became a `div`, so a click on its text no longer toggles the box.
- **Badges** (#849): `StatusBadge` has four variants (`status`, `pill`, `tag`, `role`) and tones; `.status-pill`, `.upd-pill`, `.pkg-tag`, `.badge-role`, `.role-pill` and the chips are gone. `Tag` (soon, redesign, role, lock) stays apart: it says what state a piece of the interface is in, not a value. The notch's `MeshPill` stays its own piece: it is a live link with a count.
- **Tables** (#850): `Table` writes the narrow-screen cards (`data-label`), the hidden header of an actions column, `RowActions` and an empty state. Sorting and paging are not part of it.
- **Tabs** (#851): `SegmentedTabs` with `kind` links, buttons or tabs (the roles and keys of each). The node window keeps its violet selected tab (`accent`) as V4 draws it; the theme switch keeps its ink-on-surface choice (`compact`). The terminal tab bar is not part of it: it is a terminal feature.
- **Dialogs** (#852): `Dialog` (on `Modal`) holds the title, description, busy state, error line and the Cancel/confirm row; `DialogActions` is that row. Decision taken without the maintainer, to be confirmed: the **step-up stays a native `<dialog>`** (its own layer, #425), and the **store detail moved to `Modal`** because its tests passed unchanged. Confirmation buttons now always put Cancel first.
- **Splits** (#854, #855, #857, #858, #859): `apps/builder/`, `nodes/terminals/`, `nodes/general/`, `live/`, `chrome/` and `styles/` hold what was one big file each. `styles.css` was cut with the built CSS **byte for byte identical**. `terminals.css` and the other component styles still sit in `shell/` and `styles/`; moving each next to its component is #860.
- **Notch** (#491): the centre's side border was drawn over the whole height next to the curves, which made the seam. The side and bottom line is now one `::before` with the top 28 px masked, so the outline runs curve, side, bottom, side, curve once. A sub-pixel step at a fractional position remains at zoom; real devices are not checked.
- **Visual comparison** (#847): `make visual-compare REV=<rev>` is the check of every UI pull request. It hides live values, so a change inside them is not seen. Dialogs open, Italian, several agents and the terminal in use are not covered.
- **Not verified:** nothing here ran on a real machine or in a browser other than Chromium; the look of the forms, badges and dialogs was compared with the before build only as far as the report of the pull request says.
