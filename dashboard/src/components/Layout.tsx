import type { AllHTMLAttributes, CSSProperties, ElementType } from "react";

// The layout and text helpers, so a page has no inline style for spacing or for
// the colour and size of a line of text (#853).
//
//   Box    a plain block: space above and below, `shrink` for a flex child that
//          must be allowed to get narrower than its content
//   Row    things side by side (flex): `gap`, `align`, `justify`, `wrap`;
//          `actions` is the row of buttons of a form or card (.row-actions)
//   Stack  things one under the other (a grid with a gap); `columns` sets them
//   Text   a piece of text: `tone`, `mono`, `small`, `size`, `weight`
//   Dot    the small coloured dot before a heading or a name
//
// All take `as` (the element), `mt`/`mb` (margins in px; `flush` sets all to 0)
// and the element's own attributes. Numbers are pixels.
export interface SpaceProps {
  mt?: number;
  mb?: number;
  flush?: boolean;
}

export function space({ mt, mb, flush }: SpaceProps): CSSProperties {
  return { ...(flush ? { margin: 0 } : {}), ...(mt === undefined ? {} : { marginTop: mt }), ...(mb === undefined ? {} : { marginBottom: mb }) };
}

type ElementProps = Omit<AllHTMLAttributes<HTMLElement>, "as" | "size" | "wrap" | "style" | "span"> & SpaceProps & { as?: ElementType; };

// styled leaves the style attribute out when there is nothing to say.
const styled = (style: CSSProperties) => (Object.keys(style).length ? style : undefined);
const classes = (...c: (string | false | undefined)[]) => c.filter(Boolean).join(" ") || undefined;

export function Box({ as: As = "div", mt, mb, flush, shrink, ...rest }: ElementProps & { shrink?: boolean }) {
  return <As {...rest} style={styled({ ...space({ mt, mb, flush }), ...(shrink ? { minWidth: 0 } : {}) })} />;
}

export function Row({
  as: As = "div",
  gap,
  align,
  justify,
  wrap,
  actions,
  mt,
  mb,
  flush,
  className,
  ...rest
}: ElementProps & { gap?: number; align?: "center" | "baseline"; justify?: "between" | "end"; wrap?: boolean; actions?: boolean }) {
  // An actions row is drawn by its class; the others say how they are laid out.
  const style: CSSProperties = actions
    ? space({ mt, mb, flush })
    : {
        display: "flex",
        ...(justify ? { justifyContent: justify === "between" ? "space-between" : "flex-end" } : {}),
        ...(align ? { alignItems: align } : {}),
        ...(wrap ? { flexWrap: "wrap" } : {}),
        ...(gap === undefined ? {} : { gap }),
        ...space({ mt, mb, flush }),
      };
  return <As {...rest} className={classes(actions && "row-actions", className)} style={styled(style)} />;
}

export function Stack({ as: As = "div", gap, columns, mt, mb, flush, ...rest }: ElementProps & { gap?: number; columns?: string }) {
  return <As {...rest} style={{ display: "grid", ...(columns ? { gridTemplateColumns: columns } : {}), ...(gap === undefined ? {} : { gap }), ...space({ mt, mb, flush }) }} />;
}

export type TextTone = "muted" | "faint" | "ink" | "warn" | "cpu" | "violet" | "amber" | "rose";

const COLOR: Record<Exclude<TextTone, "muted">, string> = {
  faint: "var(--faint)",
  ink: "var(--ink)",
  warn: "var(--warn)",
  cpu: "var(--chart-cpu)",
  violet: "var(--violet-ink)",
  amber: "var(--amber-ink)",
  rose: "var(--rose-ink)",
};

export function Text({
  as: As = "span",
  tone,
  mono,
  small,
  size,
  weight,
  breakAll,
  maxHeight,
  mt,
  mb,
  flush,
  className,
  ...rest
}: ElementProps & {
  tone?: TextTone;
  mono?: boolean;
  small?: boolean;
  size?: number;
  weight?: 500 | 600;
  // breakAll lets a long word without spaces (a path, a key) break anywhere.
  breakAll?: boolean;
  // maxHeight limits a block of output; its CSS scrolls it.
  maxHeight?: number;
}) {
  const style: CSSProperties = {
    ...(weight ? { fontWeight: weight } : {}),
    ...(size ? { fontSize: size } : {}),
    ...(tone && tone !== "muted" ? { color: COLOR[tone] } : {}),
    ...(breakAll ? { overflowWrap: "anywhere" } : {}),
    ...(maxHeight ? { maxHeight } : {}),
    ...space({ mt, mb, flush }),
  };
  return <As {...rest} className={classes(tone === "muted" && "muted", mono && "mono", small && "small", className)} style={styled(style)} />;
}

export function Dot({ color }: { color: string }) {
  return <span className="dot-indicator" style={{ background: color }} aria-hidden="true" />;
}
