import type { ReactNode } from "react";

// EmptyState is what a list shows when it has nothing: an icon, a line and, if
// there is a way out, one action. With a `title` the title is the bold line (V4 draws a
// 14 px title over a 12.5 px grey line) and the children are the line under it.
export function EmptyState({ icon, title, children, action }: { icon?: ReactNode; title?: ReactNode; children: ReactNode; action?: ReactNode }) {
  return (
    <div className="empty-state">
      {icon && <div className="empty-icon">{icon}</div>}
      {title ? (
        <>
          <div className="empty-title">{title}</div>
          <div className="empty-sub">{children}</div>
        </>
      ) : (
        children
      )}
      {action}
    </div>
  );
}
