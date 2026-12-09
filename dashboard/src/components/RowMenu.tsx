import { useEffect, useRef, useState, type ReactNode } from "react";
import { useT } from "../i18n";
import { icons } from "./icons";

// RowMenu is the menu of a table row's actions: a square button with three
// dots, and the actions in a panel below it. It closes on a click outside, on
// Escape (which gives the focus back to the button) and on the next click. The
// panel is not in the page until it is open, so its actions are not reachable
// by Tab while it is closed.
export function RowMenu({ name, label, children }: { name: string; label?: string; children: ReactNode }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const title = label ?? t("ui.actionsFor", { name });

  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => {
      if (!box.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("mousedown", away);
    return () => document.removeEventListener("mousedown", away);
  }, [open]);

  return (
    <div
      className="row-menu"
      ref={box}
      onKeyDown={(e) => {
        if (e.key !== "Escape" || !open) return;
        e.stopPropagation();
        setOpen(false);
        trigger.current?.focus();
      }}
    >
      <button
        ref={trigger}
        type="button"
        className="row-menu-trigger"
        aria-label={title}
        title={title}
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        {icons.more}
      </button>
      {open && <div className="row-menu-panel">{children}</div>}
    </div>
  );
}
