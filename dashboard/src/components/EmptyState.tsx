import type { ReactNode } from "react";

// EmptyState is what a list shows when it has nothing: an icon, a line and, if
// there is a way out, one action.
export function EmptyState({ icon, children, action }: { icon?: ReactNode; children: ReactNode; action?: ReactNode }) {
  return (
    <div className="empty-state">
      {icon && <div className="empty-icon">{icon}</div>}
      {children}
      {action}
    </div>
  );
}
