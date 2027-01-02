import type { FormEventHandler, HTMLAttributes, ReactNode } from "react";
import { space, type SpaceProps } from "./Layout";

// Card is a block of Settings (V4 .settings-card): a head with a title, an
// optional description and actions, then the body.
//
//   variant "plain"  the title and description sit straight on the body
//   variant "ruled"  the head has a rule under it (forms and lists)
//   variant "panel"  the bordered group of the console's pages (.panel), outside
//                    Settings: an h3 title, with `actions` at its right
//
// `as="form"` makes the card a form (give it onSubmit).
// CardGrid lays cards side by side, as many per row as fit: the installed apps
// and plugins (#794, #902).
export function CardGrid({ children }: { children: ReactNode }) {
  return <div className="apps-grid">{children}</div>;
}

export interface CardProps extends Omit<HTMLAttributes<HTMLElement>, "title" | "onSubmit" | "style" | "className">, SpaceProps {
  // title may be left out for a card that is only a framed field.
  title?: ReactNode;
  // headingId labels the card for screen readers (aria-labelledby).
  headingId?: string;
  description?: ReactNode;
  actions?: ReactNode;
  variant?: "plain" | "ruled" | "panel";
  // stack lays the body out as a column with a gap.
  stack?: boolean;
  interactive?: boolean;
  as?: "section" | "div" | "form";
  onSubmit?: FormEventHandler<HTMLFormElement>;
  children?: ReactNode;
}

export function Card({ title, headingId, description, actions, variant = "plain", stack, interactive, as = "div", onSubmit, mt, mb, flush, children, ...rest }: CardProps) {
  const panel = variant === "panel";
  const cls = [panel ? "panel" : ["settings-card", variant === "ruled" && (stack ? "ruled-stack" : "account-card")].filter(Boolean).join(" "), interactive && "card-interactive"].filter(Boolean).join(" ");
  const heading = <h3 id={headingId}>{title}</h3>;
  const head = !title ? null : panel ? (
      actions ? (
        <div className="panel-head">
          {heading}
          {actions}
        </div>
      ) : (
        heading
      )
    ) : variant === "ruled" ? (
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
  const margins = space({ mt, mb, flush });
  const labelled = { ...(headingId ? { "aria-labelledby": headingId } : {}), ...rest, style: Object.keys(margins).length ? margins : undefined };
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
