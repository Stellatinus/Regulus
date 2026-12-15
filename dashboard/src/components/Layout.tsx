import type { ComponentProps, ElementType, ReactNode } from "react";

// The layout and text helpers: what a page used to write as an inline style
// (`display: flex; gap: 8`, `font-size: 12`, `color: var(--muted)`). The look is
// in utilities.css, as classes that use the tokens; a page never writes
// `style={{` for spacing, alignment, size or colour. A value that is computed
// (a chart colour, a position, a percentage) stays a `style` with a comment.

// The gaps of the design (px): 4, 6, 8, 10, 12, 16, 24.
export type Gap = 0 | 4 | 6 | 8 | 10 | 12 | 16 | 24;

interface FlexProps {
  gap?: Gap;
  // Space above and below, in px (the margins pages put on a wrapper).
  mt?: 4 | 8 | 12 | 16;
  mb?: 4 | 8 | 10 | 12 | 16 | 18;
  // The wrapper may shrink under a long text (min-width: 0).
  shrink?: boolean;
  as?: ElementType;
  className?: string;
  children?: ReactNode;
}

const join = (...parts: (string | false | undefined)[]) => parts.filter(Boolean).join(" ") || undefined;
const space = ({ mt, mb, shrink }: Pick<FlexProps, "mt" | "mb" | "shrink">) => [mt !== undefined && `mt-${mt}`, mb !== undefined && `mb-${mb}`, shrink && "min-0"];

// Row lays its children out in a line: `align` (default centre), `justify`
// (start, between or end), `wrap` lets them go to the next line.
export function Row({ gap = 8, align = "center", justify, wrap, mt, mb, shrink, as: Tag = "div", className, ...rest }: FlexProps & { align?: "start" | "center" | "end" | "baseline" | "stretch"; justify?: "between" | "end"; wrap?: boolean } & Omit<ComponentProps<"div">, "className" | "children">) {
  return <Tag {...rest} className={join("row", `gap-${gap}`, `align-${align}`, justify && `justify-${justify}`, wrap && "wrap-row", ...space({ mt, mb, shrink }), className)} />;
}

// Stack lays its children out in a column with a gap.
export function Stack({ gap = 8, align, mt, mb, shrink, as: Tag = "div", className, ...rest }: FlexProps & { align?: "start" | "center" | "end" | "stretch" } & Omit<ComponentProps<"div">, "className" | "children">) {
  return <Tag {...rest} className={join("stack", `gap-${gap}`, align && `align-${align}`, ...space({ mt, mb, shrink }), className)} />;
}

// Text is a piece of text with a tone (a colour of the tokens), a size and a
// weight, in a span (or `as` another element). Sizes: xs 11 px, sm 12 px, md 13
// px, lg 14 px. `flush` takes the margins away (a paragraph that sits in a layout).
export function Text({
  as: Tag = "span",
  tone,
  size,
  weight,
  mono,
  anywhere,
  flush,
  mt,
  mb,
  className,
  ...rest
}: {
  as?: ElementType;
  tone?: "ink" | "muted" | "faint" | "ok" | "warn" | "crit";
  size?: "xs" | "sm" | "md" | "lg";
  weight?: "medium" | "semibold";
  mono?: boolean;
  // anywhere lets a long word or path break at any character.
  anywhere?: boolean;
  flush?: boolean;
  mt?: FlexProps["mt"];
  mb?: FlexProps["mb"];
  className?: string;
} & Omit<ComponentProps<"span">, "className">) {
  return (
    <Tag
      {...rest}
      className={join(tone && `text-${tone}`, size && `text-${size}`, weight && `text-${weight}`, mono && "mono", anywhere && "text-anywhere", flush && "m-0", ...space({ mt, mb }), className)}
    />
  );
}
