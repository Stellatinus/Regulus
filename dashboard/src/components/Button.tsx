import type { ComponentProps, CSSProperties } from "react";

// Button is the one button of the dashboard. A look is a variant, never a new
// component: add a variant here when a screen needs one that is missing.
//
//   default  the plain button
//   primary  the main action of a form or card (white, "signal")
//   danger   a destructive action, outlined; danger-solid is the confirmed one
//   link     text only
//   action   a small tool button of a toolbar or header (V4 .action-btn)
//   cta      the violet call to action of a screen (V4 .primary-cta-btn)
//   action-danger  an `action` button for a destructive step, its word in the rose of the theme
//   bare     no look of its own: `className` draws all of it (the button
//            stretched over a clickable card)
//
// `size` is for a button in a dense row: "short" (a 31 px call to action),
// "mini" (a small tool button beside a field label), "icon" (only an icon).
// `tone="rose"` writes its word in the rose of the theme.
export type ButtonVariant = "default" | "primary" | "danger" | "danger-solid" | "link" | "action" | "action-danger" | "cta" | "bare";
export type ButtonShape = "default" | "round";
export type ButtonTone = "rose" | "orange" | "yellow" | "amber" | "red" | "blue";

const CLASS: Record<ButtonVariant, string | undefined> = {
  default: undefined,
  primary: "primary",
  danger: "danger",
  "danger-solid": "danger solid",
  link: "link",
  action: "action-btn",
  "action-danger": "action-btn rose",
  cta: "primary-cta-btn",
  bare: undefined,
};

const SIZE: Record<"short" | "mini" | "icon", CSSProperties> = {
  short: { height: 31, padding: "0 11px" },
  mini: { padding: "3px 9px", fontSize: 11 },
  icon: { padding: "4px 7px" },
};

// ComponentProps carries `ref` (React 19 passes it as a prop), which tabs and dialogs need.
export interface ButtonProps extends ComponentProps<"button"> {
  variant?: ButtonVariant;
  // busy sets aria-busy and disables the button while a request runs.
  busy?: boolean;
  size?: keyof typeof SIZE;
  shape?: ButtonShape;
  tone?: ButtonTone;
}

// type defaults to "button": a button inside a form submits only when it says so.
export function Button({ variant = "default", busy, size, shape, tone, className, type = "button", disabled, ...rest }: ButtonProps) {
  const cls = [CLASS[variant], shape === "round" && "btn-round", tone && tone !== "rose" && `btn-tone-${tone}`, className].filter(Boolean).join(" ") || undefined;
  const style = size || tone === "rose" ? { ...(size ? SIZE[size] : {}), ...(tone === "rose" ? { color: "var(--rose-ink)" } : {}) } : undefined;
  return <button type={type} style={style} className={cls} disabled={disabled || busy} aria-busy={busy || undefined} {...rest} />;
}
