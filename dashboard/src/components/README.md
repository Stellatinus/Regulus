# components

Shared pieces of the dashboard. **Rule: whatever repeats is a component here, and so is each single piece of a screen. One component with variants (a `Button` with a `variant`), never `Button1`, `Button2`. Use what exists; add to it, do not redraw it in another style without a strict need.** See `docs/design-system.md`, "Components".

Import from `./components` (the `index.ts`). No data fetching and no written-out strings in a component.

| Component | Use |
|---|---|
| `Modal`, `useModal`, `Layer`, `DetailsDialog` | a dialog over the page; the full content of something |
| `Dialog`, `DialogActions` | a question or form over the page: `title`, `description`, `onSubmit` or `onConfirm`, `busy`, `error`, `submitLabel`, `cancelLabel`, `danger`, `footer`; `DialogActions` is the row of buttons (`flush`) |
| `ConfirmButton` | a destructive action that asks in place |
| `RowActions` | a table row's actions (a menu on narrow screens) |
| `RowMenu` | a table row's actions behind a three-dot button, at any width |
| `Table` | a data table: columns, rows, `data-label`s, one card per row on narrow screens, `actions` (RowActions), `empty` |
| `CopyButton`, `CopyIconButton`, `copyText` | copy a value |
| `PanelBoundary` | keep an error inside one panel |
| `useMediaQuery`, `NARROW` | follow a media query |
| `icons` | the inline icon set |

| `Button` | every button; `variant`: default, primary, danger, danger-solid, link, action, cta, bare (no look of its own: a click target a class gives a shape, as the stretched button of a Store card); `busy` |
| `Card` | a Settings block: `title`, `description`, `variant` plain or ruled, `stack`, `as` section/div/form; `variant="panel"` is the bordered group of a page (`level`, `actions` at the right of the title, `role`, `aria-label`) |
| `Row`, `Stack`, `Text` | layout and text without an inline style: `Row` (a line) and `Stack` (a column) take `gap`, `mt`, `mb`, `shrink`, `align`, `justify`, `wrap`; `Text` takes `tone` (ink, muted, faint, ok, warn, crit), `size` (xs 11, sm 12, md 13, lg 14 px), `weight`, `mono`, `anywhere`, `flush`. A value computed at run time (a width, a position, a colour from data) stays a `style`, with a comment that says `computed` |
| `PageHeader` | the head of a page or a panel (`level`, `subtitle`, `actions`) |
| `Field`, `FormGrid`, `Hint` | a label, its control and its `hint`/`error`/`required` (`layout` stack or inline; `id` names the control and `<id>-hint`); two columns of fields |
| `Input`, `Select`, `Textarea`, `Checkbox`, `Radio` | the controls of a form: wired to the Field around them (id, aria-describedby, required, invalid); `mono`, `compact`, `width` auto/narrow; `Select` takes `options` as data (`attrs` for the rest of an `<option>`, such as `lang`); `Checkbox` and `Radio` carry their own label (`variant` check, choice) |
| `SettingRow`, `Switch` | a Settings row and its on/off switch |
| `PickList` | a list to tick some items from: search box, shortcuts (`shortcuts`: label and the ids it ticks), clear, one ticked row per item (`items`, `selected`, `onChange`); no data, every label comes as a prop (the apt card's "choose packages") |
| `Notice` | how a request ended: `kind` error (role alert) or success/warn/info (role status); `box`, `card`, `banner`, `note` (a line of text, amber for warn), `callout` (a block that holds something shown once); `role` overrides the kind's (`alert`, or `none` for a plain remark) (the framed red or amber message of a thing that is not reachable: `kind="info"` for a fact that is not an alert) |
| `StatusBadge` | every badge: `variant` status (dot and word, `state`), pill (tinted word, `tone` ok/warn/crit/mesh/apt/neutral, or `state` with a dot), tag (neutral monospace: a package, a permission; `onClick` makes it a button), role (a node type's colour) |
| `FactList` | name and value rows; `variant="specs"` is the framed panel of the node window, a row may give its value a `tone` (ok, warn, crit) |
| `EmptyState` | what a list shows when it is empty (`Table` shows it by itself with its `empty` prop); `variant="stage"` fills a whole workspace (the terminals) |
| `SegmentedTabs` | the segmented bar, `kind`: **links** for pages of a section (Services, Admin: `<a href>`, aria-current), **buttons** for a choice among a few values (theme: aria-pressed), **tabs** for real tabs over a panel (node window: tablist, arrows, Home/End). `compact` for the top bar. The terminals' tab bar (rename, reorder, drag) is its own, a terminal feature |
| `Tag` | a small state label: `variant` soon (not developed), redesign (not in V4), role, lock |
| `Avatar`, `ProfileHero` | the picture or initials (`size="sm"`: the small one of the account menu and the Accounts table), and the head of the personal settings |
| `WelcomeHero` | the head of the dashboard: badge, title, line, actions |
| `BentoGrid`, `BentoCard` | the dashboard grid and one widget's card (`span` 4/6/8/12, `height` 1/2) |
| `WidgetGroup`, `WidgetOption` | the widget picker: an app's group and one widget's switch |
| `ChoiceCard`, `ChoiceGrid` | an option shown as a card (a theme, a channel), `selected` and `disabled` with a reason |
| `SelectBox`, `BulkBar` | the tick of a list row, and the strip above a list with select-all, the count and the actions of the group (Nodes page, #883) |
| `ProgressBar` | one step of a run: phase words, optional percent, `tone` mesh, apt or failed |
| `SecurityMeter` | the state line of the security card, with a switch |

`guard.test.ts` fails when a page writes by hand a card, a hint, an alert line, a page header, a status badge, a table, tabs, a dialog button row, a `<label>`, an `<input>`, a `<select>` or a `<textarea>`.
