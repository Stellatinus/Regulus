import { useEffect, type ReactNode } from "react";

export interface DrawerProps {
  open: boolean;
  onClose: () => void;
  side?: "left" | "right";
  title: ReactNode;
  subtitle?: ReactNode;
  badge?: ReactNode;
  headerActions?: ReactNode;
  closeLabel?: string;
  children: ReactNode;
}

// Drawer is a V5 slide-over panel (left dock-aligned for Disks, right slide-over
// for Service/App settings, #1470). Closes on backdrop click and Escape.
export function Drawer({
  open,
  onClose,
  side = "right",
  title,
  subtitle,
  badge,
  headerActions,
  closeLabel = "Close",
  children,
}: DrawerProps) {
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);

  if (!open) return null;

  return (
    <div
      className={`drawer-backdrop drawer-${side}`}
      role="presentation"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <aside className="drawer-panel" role="dialog" aria-modal="true" aria-label={typeof title === "string" ? title : undefined}>
        <header className="drawer-head">
          <div className="drawer-head-main">
            <div className="drawer-title-row">
              <h3 className="drawer-title">{title}</h3>
              {badge}
            </div>
            {subtitle && <div className="drawer-subtitle">{subtitle}</div>}
          </div>
          <div className="drawer-head-actions">
            {headerActions}
            <button type="button" className="drawer-close" onClick={onClose} aria-label={closeLabel}>
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <line x1="18" y1="6" x2="6" y2="18" />
                <line x1="6" y1="6" x2="18" y2="18" />
              </svg>
            </button>
          </div>
        </header>
        <div className="drawer-body">{children}</div>
      </aside>
    </div>
  );
}
