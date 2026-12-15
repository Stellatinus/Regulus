import type { FormEventHandler, ReactNode } from "react";

// Card is a block of Settings (V4 .settings-card): a head with a title, an
// optional description and actions, then the body.
//
//   variant "plain"  the title and description sit straight on the body
//   variant "ruled"  the head has a rule under it (forms and lists)
//   variant "panel"  the bordered group of a page (V4 .panel): an optional title
//                    in the panel's small caps, `actions` at the right of it
//                    (the + of a list), `level` the heading level (3 by default)
//
// `as="form"` makes the card a form (give it onSubmit).
export interface CardProps {
  // title may be left out for a card that is only a framed field.
  title?: ReactNode;
  // headingId labels the card for screen readers (aria-labelledby).
  headingId?: string;
  description?: ReactNode;
  actions?: ReactNode;
  variant?: "plain" | "ruled" | "panel";
  // level is the heading level of a panel's title.
  level?: 2 | 3;
  role?: "status" | "alert";
  "aria-label"?: string;
  // stack lays the body out as a column with a gap.
  stack?: boolean;
  as?: "section" | "div" | "form";
  onSubmit?: FormEventHandler<HTMLFormElement>;
  children?: ReactNode;
}

export function Card({ title, headingId, description, actions, variant = "plain", level = 3, role, "aria-label": ariaLabel, stack, as = "div", onSubmit, children }: CardProps) {
  if (variant === "panel") {
    const H = `h${level}` as "h2" | "h3";
    const named = { role, "aria-label": ariaLabel, ...(headingId ? { "aria-labelledby": headingId } : {}) };
    const head = title ? actions ? (
      <div className="panel-head">
        <H id={headingId}>{title}</H>
        {actions}
      </div>
    ) : (
      <H id={headingId}>{title}</H>
    ) : null;
    const inner = (
      <>
        {head}
        {description && <p>{description}</p>}
        {children}
      </>
    );
    if (as === "form") {
      return (
        <form className="panel" onSubmit={onSubmit} {...named}>
          {inner}
        </form>
      );
    }
    const Panel = as;
    return (
      <Panel className="panel" {...named}>
        {inner}
      </Panel>
    );
  }
  const cls = ["settings-card", variant === "ruled" && (stack ? "ruled-stack" : "account-card")].filter(Boolean).join(" ");
  const head = !title ? null : variant === "ruled" ? (
      <div className="settings-card-head">
        <h3 id={headingId} className="settings-card-title">
          {title}
        </h3>
        {actions}
      </div>
    ) : (
      <>
        <div id={headingId} className="settings-card-title">
          {title}
        </div>
        {description && <p className="settings-card-desc">{description}</p>}
      </>
    );
  const body = stack ? <div className="settings-card-stack">{children}</div> : children;
  const labelled = headingId ? { "aria-labelledby": headingId } : {};
  if (as === "form") {
    return (
      <form className={cls} onSubmit={onSubmit} {...labelled}>
        {head}
        {body}
      </form>
    );
  }
  const Tag = as;
  return (
    <Tag className={cls} {...labelled}>
      {head}
      {variant === "ruled" && description && <p className="settings-card-desc">{description}</p>}
      {body}
    </Tag>
  );
}
