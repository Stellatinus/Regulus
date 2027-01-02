# components

Shared pieces of the dashboard. **Rule: whatever repeats is a component here, and so is each single piece of a screen. One component with variants (a `Button` with a `variant`), never `Button1`, `Button2`. Use what exists; add to it, do not redraw it in another style without a strict need.** See `docs/design-system.md`, "Components".

Import from `./components` (the `index.ts`). No data fetching and no written-out strings in a component.

| Component | Use |
|---|---|
| `Modal`, `useModal`, `Layer`, `DetailsDialog` | a dialog over the page; the full content of something |
| `Drawer` | a V5 slide-over drawer (`side` left or right), closes on backdrop click and Escape |
| `Dialog`, `DialogActions` | a question or form over the page: `title`, `description`, `onSubmit` or `onConfirm`, `busy`, `error`, `submitLabel`, `cancelLabel`, `danger`, `footer`; `DialogActions` is the row of buttons (`flush`) |
| `ConfirmButton` | a destructive action that asks in place |
| `RowActions` | a table row's actions (a menu on narrow screens) |
| `RowMenu` | a table row's actions behind a three-dot button, at any width |
| `NativeDialog` | a form in the browser's own modal dialog (top layer), only for what must sit above every window: the step-up (#425); `labelledBy`, `onClose`, `onSubmit` |
| `Table` | a data table: columns, rows, `data-label`s, one card per row on narrow screens, `actions` (RowActions), `empty` |
| `CopyButton`, `CopyIconButton`, `copyText` | copy a value |
| `PanelBoundary` | keep an error inside one panel |
| `useMediaQuery`, `NARROW` | follow a media query |
| `icons` | the inline icon set |
| `StatusList` | lines that each start with a word on a badge (the checks of a dry run, the history of runs); `items` with `tone`, `word` and optional quiet `details` |

| `Button` | every button; `variant`: default, primary, danger, danger-solid, link, action, action-danger, cta, bare (the caller's class draws it); `size` short, mini, icon; `tone` rose; `busy` |
| `CardGrid` | cards side by side, as many per row as fit (installed apps and plugins) |
| `Card` | a block with a title: `title`, `description`, `variant` plain or ruled (Settings) or panel (the bordered group of the console's pages, `actions` at the right of the title), `stack`, `as` section/div/form |
| `PageHeader` | the head of a page or a panel (`level`, `subtitle`, `actions`; `look="v4"` draws it as the V4 file does: actions centred, 20 px title) |
| `Field`, `FormGrid`, `Hint` | (`Hint` `variant` section, fine for the Store's grey lines; `mono`, `busy`) a label, its control and its `hint`/`error`/`required` (`layout` stack or inline; `id` names the control and `<id>-hint`); two columns of fields |
| `Input`, `Select`, `Textarea`, `Checkbox`, `Radio` | the controls of a form: wired to the Field around them (id, aria-describedby, required, invalid); `mono`, `compact`, `width` auto/narrow; `Select` takes `options` as data; `Checkbox` and `Radio` carry their own label (`variant` check, choice) |
| `ZoneSelect` | a `Select` of IANA time zones; the empty value means none chosen and `defaultLabel` says what is used then |
| `SettingRow`, `Switch` | a Settings row and its on/off switch (`tone="ok"`: green when on, the V4 switch of a list row) |
| `PickList` | a list to tick some items from: search box, shortcuts (`shortcuts`: label and the ids it ticks), clear, one ticked row per item (`items`, `selected`, `onChange`); no data, every label comes as a prop (the apt card's "choose packages") |
| `Notice` | how a request ended: `kind` error (role alert) or success/warn/info (role status); `box`, `card`, `look` note or callout, `role` to change or drop the role |
| `Box`, `Row`, `Stack` | spacing instead of inline styles: a plain block (`mt`, `mb`, `shrink`), things side by side (`gap`, `align`, `justify`, `wrap`; `actions` for a row of buttons), things one under the other (`gap`, `columns`) |
| `Text`, `Dot` | a piece of text with a `tone`, `mono`, `small`, `size`, `weight`; the coloured dot before a heading |
| `CatalogIcon` | the tinted first letter of a catalog item |
| `StatusBadge` | every badge: `variant` status (dot and word, `state`), soft (a quiet neutral label in the text font: a source, V4 `.upd-pill.ok`), pill (tinted word, `tone` ok/warn/crit/mesh/apt/neutral, or `state` with a dot), tag (neutral monospace: a package, a permission; `onClick` makes it a button), role (a node type's colour) |
| `FactList` | name and value rows |
| `EmptyState` | what a list shows when it is empty (`title` for the bold line over the grey one) |
| `SegmentedTabs` | the segmented bar, `kind`: **links** for pages of a section (Services, Admin: `<a href>`, aria-current), **buttons** for a choice among a few values (theme: aria-pressed), **tabs** for real tabs over a panel (node window: tablist, arrows, Home/End). `compact` for the top bar. The terminals' tab bar (rename, reorder, drag) is its own, a terminal feature |
| `Tag` | a small state label: `variant` soon (not developed), redesign (not in V4), role, lock |
| `Avatar`, `ProfileHero` | the picture or initials, and the head of the personal settings |
| `WelcomeHero` | the head of the dashboard: badge, title, line, actions |
| `BentoGrid`, `BentoCard` | the dashboard grid and one widget's card (`span` 4/6/8/12, `height` 1/2) |
| `WidgetGroup`, `WidgetOption` | the widget picker: an app's group and one widget's switch |
| `ChoiceCard`, `ChoiceGrid` | an option shown as a card (a theme, a channel), `selected` and `disabled` with a reason |
| `SelectBox`, `BulkBar` | the tick of a list row, and the strip above a list with select-all, the count and the actions of the group (Nodes page, #883) |
| `ProgressBar` | one step of a run: phase words (optional), optional percent, `tone` mesh, apt, failed or step (the Store's, with `failed`), `announce` box, text or none |
| `FlowCard`, `FlowList`, `FlowStrip`, `FlowChip`, `FlowArrow` | the list of automations (V4 `.auto-card`): a row with a name, a badge, a mono meta line, a strip of chips (`variant` trigger, requires, action) and the actions; `paused` dims it |
| `FlowCanvas`, `FlowNode`, `FlowConnector` | the dotted board of the flow and its boxes (`variant` trigger, requires, action; `mono` for the detail; `joined` draws the connector above); colours are tokens, the board has `--canvas` and `--canvas-dot` |
| `EditorShell`, `EditorAside`, `EditorPanel`, `EditorBar`, `StepCard` | an editor: the form and its preview side by side (`EditorShell` is a form with `onSubmit`), the framed column, a heading line with one action, one numbered step with its remove button |
| `LogViewer` | the last lines of a log, followed: `lines` (`text`, optional `time` and `level` info/warn/error), `label`, a `follow` switch (`followLabel`, `onFollowChange`; scrolling up by hand turns it off), `empty`, `levelLabels` for screen readers; the list is a focusable `role="log"` region scrolled with the keyboard; the page fetches and keeps the last lines, the viewer shows them (the app page, #1119) |
| `Availability` | why a feature the person may use cannot be used now (`state` unavailable, with `reason` and `action`), or a partly built one locked and labelled (`state` alpha, beta; children are drawn disabled); `inline` next to a control. The rule is `access.ts`: without the permission nothing is drawn (UX-3) |
| `SecurityMeter` | the state line of the security card, with a switch |

## Snippets

```tsx
<PageHeader title={t("x.title")} subtitle={t("x.subtitle")} actions={<Button variant="primary">{t("x.add")}</Button>} />

<Card as="section" variant="panel" headingId="x-heading" title={t("x.title")} mt={16}>
  <Hint>{t("x.hint")}</Hint>
  <FormGrid>
    <Field label={t("x.name")} required><Input value={name} onChange={onName} /></Field>
    <Field label={t("x.kind")}><Select options={kinds} value={kind} onChange={onKind} /></Field>
  </FormGrid>
  {error && <Notice kind="error">{error}</Notice>}
  <Row actions as="p">
    <Button type="submit" busy={busy}>{t("x.save")}</Button>
  </Row>
</Card>

<Table rows={rows} rowKey={(r) => r.id} columns={columns} empty={t("x.empty")} />

<Dialog title={t("x.confirm")} onClose={close} onConfirm={apply} submitLabel={t("x.yes")} cancelLabel={t("x.no")} />

<Row justify="between" align="center" gap={8} wrap>
  <Text tone="muted" small>{t("x.note")}</Text>
  <StatusBadge state="ok">{t("x.on")}</StatusBadge>
</Row>
```

The gallery (`#/components` in development, `examples.tsx`) shows every component rendered.

## What enforces the rule

- ESLint (`eslint-components-first.js`, `make lint`): a page does not write `<button>`, `<input>`, `<select>`, `<textarea>`, `<label>`, `<table>` or `<dialog>`, nor a class a component owns (`panel`, `note`, `callout`, `notice`, `settings-card`, `row-actions`, ...), and an inline style needs a comment that says why.
- `guard.test.ts` (`make test`): no card, hint, alert line, page header, status badge, table, tabs, dialog row or form control written by hand.
- `readme.test.ts`: every export of `index.ts` is named here and in `docs/design-system.md`.
- `gallery.test.tsx`: every component has an example.
