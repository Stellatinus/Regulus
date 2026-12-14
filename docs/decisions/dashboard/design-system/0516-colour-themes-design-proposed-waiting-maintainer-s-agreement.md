# Colour themes: the design (#516)

- **Status:** partly superseded
- **Superseded by:** [Colour themes: built as the style, with a density (#866)](0866-colour-themes-built-style-density.md), for points 1 to 5 and 7; point 6 is still open
- **Issues:** #516
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UX-5, UX-4, UX-6, ENG-3, SEC-11
- **Contradicts:** ARCH-9, the choice is kept in the browser, not in the hub database (no issue yet; #474 is the design of settings kept on the hub)
- **Moved from:** `docs/decisions.md`, "Colour themes (design, **proposed, waiting for the maintainer's agreement**, #516)" (#990)

Written as a design, with **no code until it was agreed** (ENG-3); it was built in #866 (see the file linked above), under the name *style* where this design says *palette*. It is the design of #516, now written against design v3.2 ([design-system.md](../../../design-system.md)), which draws the first three cards.

**What v3.2 draws.** In *Settings > Appearance* three cards, each a swatch (a background and an accent) and a name: **Regulus Dark** (`#0e1014`, accent violet `#8b5cf6`), **Obsidian OLED** (`#050608`, cyan `#06b6d4`) and **Slate** (`#181c24`, emerald `#10b981`; the file says "Slate Grigio"). It draws **only the swatch**: not the other tokens, not a light variant, not how charts or status colours change. Everything below those two colours is a proposal.

**1. The name of the current palette (#516 point 1).** v3.2 names it **Regulus Dark**. Proposed: adopt it as the name of the current palette, in English and Italian alike (a proper name).

**2. Two axes, as #516 proposed, with one consequence.** *Mode* (system, light, dark: `regulus.theme`) and *palette* (a new `regulus.palette`) are independent, and a palette is a set of design tokens with a variant per mode it supports. v3.2's three are all dark, and a light OLED palette has no meaning, so a palette says which modes it has: **Regulus**: dark and light (the light set exists, derived, and is not the maintainer's design); **Obsidian OLED**: dark only; **Slate**: dark only. Choosing a dark-only palette while the mode is light or system uses its dark set, and the mode control says so instead of looking broken. **The alternative** is one list of complete themes (Regulus Dark, Obsidian OLED, Slate, Light) with no second axis, which is what the cards look like; it is simpler for the person and loses #516's "any palette in any mode". **Decision needed: two axes, or one list.** Proposed: two axes.

**3. How it works.** A palette is the set of CSS custom properties the dashboard already has (`--bg`, `--surface`, `--surface-2`, `--surface-deep`, `--ink`, `--muted`, `--faint`, `--line*`, `--ok/--warn/--crit/--info/--off`, `--series-*`, `--notch-*`, `--glass`, `--hover`, `--scrim`, the shadows and `--accent-mesh`), set under `:root[data-palette="<id>"]`, with the dark and light variants as the mode already does; no component hard-codes a colour (UX-4; a test over `styles.css` and `shell.css` can check it). The choice is kept in the browser (`regulus.palette`; absent means `regulus`; no migration), next to the mode. A hub-wide or per-account choice needs a place to keep settings (#474) and is not part of this. The frames of plugins get the palette's variables through the `theme` message they already receive, so a plugin follows it without change.

**4. Proposed values (mine, to be corrected).** From the swatch only: Obsidian OLED `--bg #050608`, `--surface #0b0d12`, `--surface-2 #11141a`, `--surface-deep #08090c`; Slate `--bg #181c24`, `--surface #1f242e`, `--surface-2 #272d39`, `--surface-deep #14181f`. Text, status and series colours keep their values. The accent changes `--accent-mesh` and the selected state only: white stays the primary action.

**5. Contrast (WCAG AA, UX-6), measured on those values.** Body text (`--ink`, `--muted`) is far above 4.5:1 on every surface of the three (lowest: `--muted` on Slate's `--surface-2`, 5.4). Status colours are above 5:1 everywhere. **Two things the test will have to decide, found while checking:** (a) `--faint` (`#70798d`, hints and placeholders) is already **below 4.5:1 in the current palette** (4.0 on `--surface`, 3.7 on `--surface-2`) and lower on Slate (3.6, 3.2): either it is lightened in all palettes or it is allowed for non-essential text only, and the test says which (#571); (b) the violet accent (`#8b5cf6`) is 4.0:1 on Slate's `--surface-2`, so it must not carry text there. The cyan and emerald accents pass (6.7 or more).

**Built in #866 (2026-12-09):** moved to [Colour themes: built as the style, with a density](0866-colour-themes-built-style-density.md).

**6. Not decided here.** The themes #516 proposed besides these (Sand, Christmas, Ocean, Dusk, a high-contrast one): v3.2 replaces the first set, and the others can follow, with original names only; whether a seasonal theme is shown only in season (proposed: always selectable); the Italian names (a proper name stays as it is).

**7. When agreed:** the build is a separate issue (the cards in *Appearance*, the three token sets, the AA test, the plugin frame check) with a "Done when" line, and `docs/glossary.md` has *palette* and *mode* (added here as **proposed**). *Since then:* the build was #866, with the AA test (`contrast.test.ts`); the plugin frames do not know the style yet, and the glossary has both words, *palette* noted as built as the *style*.
