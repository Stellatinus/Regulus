import type { ComponentProps } from "react";

// Button is the one button of the dashboard. A look is a variant, never a new
// component: add a variant here when a screen needs one that is missing.
//
//   default  the plain button
//   primary  the main action of a form or card (white, "signal")
//   danger   a destructive action, outlined; danger-solid is the confirmed one
//   link     text only
//   action   a small tool button of a toolbar or header (V4 .action-btn)
//   cta      the violet call to action of a screen (V4 .primary-cta-btn)
//   bare     no look of its own: the button is a click target that a class of
//            the page gives a shape (the stretched button of a card, #618)
export type ButtonVariant = "default" | "primary" | "danger" | "danger-solid" | "link" | "action" | "cta" | "bare";

const CLASS: Record<ButtonVariant, string | undefined> = {
  default: undefined,
  primary: "primary",
  danger: "danger",
  "danger-solid": "danger solid",
  link: "link",
  action: "action-btn",
  cta: "primary-cta-btn",
  bare: "bare-btn",
};

// ComponentProps carries `ref` (React 19 passes it as a prop), which tabs and dialogs need.
export interface ButtonProps extends ComponentProps<"button"> {
  variant?: ButtonVariant;
  // busy sets aria-busy and disables the button while a request runs.
  busy?: boolean;
}

// type defaults to "button": a button inside a form submits only when it says so.
export function Button({ variant = "default", busy, className, type = "button", disabled, ...rest }: ButtonProps) {
  const cls = [CLASS[variant], className].filter(Boolean).join(" ") || undefined;
  return <button type={type} className={cls} disabled={disabled || busy} aria-busy={busy || undefined} {...rest} />;
}
