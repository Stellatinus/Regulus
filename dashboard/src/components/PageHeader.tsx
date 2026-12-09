import type { ReactNode } from "react";

// PageHeader is the head of a page (V4 .section-header): the title, a line
// under it and, at the right, the page's actions.
// `level` is the heading level (2 for a page, 3 or 4 for a panel inside one);
// `muted` writes the subtitle in the grey of panels; `count` puts a count pill after
// the title (how many of a thing the section holds).
export function PageHeader({ title, id, subtitle, actions, level = 2, muted, count }: { title: ReactNode; id?: string; subtitle?: ReactNode; actions?: ReactNode; level?: 2 | 3 | 4; muted?: boolean; count?: number }) {
  const H = `h${level}` as "h2" | "h3" | "h4";
  return (
    <div className="section-header">
      <div>
        <H id={id}>
          {title}
          {count !== undefined && <span className="seg-count"> {count}</span>}
        </H>
        {subtitle && <p className={muted ? "muted" : undefined}>{subtitle}</p>}
      </div>
      {actions}
    </div>
  );
}
