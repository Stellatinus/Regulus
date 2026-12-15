import type { ReactNode } from "react";

// EmptyState is what a list shows when it has nothing: an icon, a line and, if
// there is a way out, one action. `variant="stage"` is the dashed, frameless one
// that fills the whole area of a workspace (the terminals of the node window)
// and is announced as a status.
export function EmptyState({ icon, children, action, variant }: { icon?: ReactNode; children: ReactNode; action?: ReactNode; variant?: "stage" }) {
  return (
    <div className={variant === "stage" ? "empty-state stage" : "empty-state"} role={variant === "stage" ? "status" : undefined}>
      {icon && <div className="empty-icon">{icon}</div>}
      {children}
      {action}
    </div>
  );
}
