# Shared component look review and universal V4 style tokens (#888, #1173)

- **Date:** 2026-12-29
- **Status:** accepted
- **Issues:** #888, #1173
- **Principles:** `UX-4`, `UX-5`, `UX-6`

## Context

1. **#888:** PR #891 unified shared forms, badges, tabs, and confirmation dialogs (`#848`–`#852`), introducing small height and fill differences across Admin, Account, Updates, Settings, Store, and the Nodes add panel.
2. **#1173:** Matching the automation designer to V4 (`#476`) introduced opt-in `.section-header.v4`, `Switch tone="ok"`, and editor-scoped `.action-btn` / `.primary-cta-btn` measures while other pages kept the older defaults.

## Decision

1. **#888 (Shared component look):** Accept the unified shared component look from PR #891 across forms, badges, tabs, and confirmation dialogs. In the Nodes toolbar, replace the visible `"Filter"` text label on the filter button with a funnel icon while keeping `aria-label` and `title` for accessibility (`UX-6`).
2. **#1173 (Universal V4 style tokens):** Define universal component style tokens (`--header-*`, `--btn-action-*`, `--btn-cta-*`, `--switch-*`) in `dashboard/src/styles/tokens.css` alongside the colour and theme variants, and apply them by default across `PageHeader.css`, `Button.action.css`, and `input.switch` so themes can override both colours and component styles in one place. Keep `select`'s token-coloured custom arrow (`28px` right padding) as an intentional divergence (`UX-5`) so contrast holds across dark and light themes.
