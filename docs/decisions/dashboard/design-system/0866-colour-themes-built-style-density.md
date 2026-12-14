# Colour themes: built as the style, with a density (#866)

- **Status:** decided
- **Issues:** #866, #516, #863
- **Date:** 2026-12-09
- **Principles:** UX-5, UX-6, UX-4
- **Contradicts:** ARCH-9, the style and the density are kept in the browser, not in the hub database (no issue yet; #474 is the design of settings kept on the hub)
- **Split from:** [Colour themes: the design (#516)](0516-colour-themes-design-proposed-waiting-maintainer-s-agreement.md) (#1002)

**One word, one meaning.** The design of #516 calls the second axis the *palette* (`regulus.palette`, `data-palette`); the build names it the **style** (`regulus.style`, `data-style`), and only the style exists in the code (`dashboard/src/theme.tsx`). The *mode* stays dark, light or system (`regulus.theme`).

Built in #866 (2026-12-09), as the issue asks, **with these choices to confirm.** The three cards and the density select work; they are kept in this browser (`regulus.style`, `regulus.density`, next to `regulus.theme`; per user later, with the layout). It follows "two axes, with one consequence" (point 2 of the design), with the second axis named *style* (`data-style` on `<html>`): Obsidian OLED and Slate are dark only, so **choosing one while the mode is light makes the mode dark** (the mode control then shows Dark, not a broken state), and choosing Light afterwards turns the style off (Regulus). Values are the proposals of point 4 of the design, with Obsidian's `--surface` `#0d0f14` and Slate's `--muted`, `--faint`, `--off` lightened where `contrast.test.ts` needed it: it now measures all four sets (dark, light, obsidian, slate) on every surface. The accent changes only `--accent-mesh`. **Density** is one token, `--density` (0.8 compact, 1 standard, 1.2 relaxed), that multiplies the padding of cards, panels, table cells and bento cells and the gap of the bento grid; other spacing does not follow it yet. Plugin frames get the dark tokens through the `theme` message and do not know `style` yet.
