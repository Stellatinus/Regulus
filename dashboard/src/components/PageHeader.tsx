import type { ReactNode } from "react";

// PageHeader is the head of a page (V4 .section-header): the title, a line
// under it and, at the right, the page's actions.
// `level` is the heading level (2 for a page, 3 or 4 for a panel inside one);
// `muted` writes the subtitle in the grey of panels.
export function PageHeader({ title, id, subtitle, actions, level = 2, muted }: { title: ReactNode; id?: string; subtitle?: ReactNode; actions?: ReactNode; level?: 2 | 3 | 4; muted?: boolean }) {
  const H = `h${level}` as "h2" | "h3" | "h4";
  return (
    <div className="section-header">
      <div>
        <H id={id}>{title}</H>
        {subtitle && <p className={muted ? "muted" : undefined}>{subtitle}</p>}
      </div>
      {actions}
    </div>
  );
}
