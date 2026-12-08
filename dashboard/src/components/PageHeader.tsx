import type { ReactNode } from "react";

// PageHeader is the head of a page (V4 .section-header): the title, a line
// under it and, at the right, the page's actions.
export function PageHeader({ title, id, subtitle, actions }: { title: ReactNode; id?: string; subtitle?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="section-header">
      <div>
        <h2 id={id}>{title}</h2>
        {subtitle && <p>{subtitle}</p>}
      </div>
      {actions}
    </div>
  );
}
