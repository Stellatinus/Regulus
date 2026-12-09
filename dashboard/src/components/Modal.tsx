import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useT } from "../i18n";

// useModal is the state of a popup opened by a button: open, show and hide, and
// the ref to put on the button that opens it. Hiding puts the focus back on
// that button (#514).
export function useModal() {
  const trigger = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const show = useCallback(() => setOpen(true), []);
  const hide = useCallback(() => {
    setOpen(false);
    setTimeout(() => trigger.current?.focus(), 0);
  }, []);
  return { open, show, hide, trigger };
}

// Layer draws its children in their own element at the end of <body>, and makes
// everything else in <body> inert while it is there: the page behind a window
// or a modal can no longer be clicked, focused or read by a screen reader, so
// it does not only look out of reach (#611). Layers stack: a layer opened over
// another makes that one inert too, and closing it gives it back.
export function Layer({ children }: { children: ReactNode }) {
  const [host] = useState(() => document.createElement("div"));
  useLayoutEffect(() => {
    document.body.appendChild(host);
    const others = Array.from(document.body.children).filter((el): el is HTMLElement => el !== host && el instanceof HTMLElement && el.tagName !== "SCRIPT");
    const before = others.map((el) => el.hasAttribute("inert"));
    others.forEach((el) => el.setAttribute("inert", ""));
    return () => {
      others.forEach((el, i) => el.toggleAttribute("inert", before[i]));
      host.remove();
    };
  }, [host]);
  return createPortal(children, host);
}

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

// Modal is a real dialog over the page: labelled by the element `labelId`
// names, it takes the focus, keeps Tab inside, and closes on Escape and on a
// click outside it. The caller closes it on success and on Cancel too. `role`
// is "alertdialog" for a question that must be answered; `zIndex` raises it
// over another layer (a window that is already open).
export function Modal({ labelId, onClose, className, role = "dialog", zIndex = 90, children }: { labelId: string; onClose: () => void; className?: string; role?: "dialog" | "alertdialog"; zIndex?: number; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    // A dialog can name the control that takes the focus (data-autofocus):
    // the safe one of a question, never the one that confirms (#693).
    const first = ref.current?.querySelector<HTMLElement>("[data-autofocus]") ?? ref.current?.querySelector<HTMLElement>("input, select, textarea, button");
    first?.focus();
  }, []);
  return (
    <Layer>
      <div
        className="node-backdrop edit-backdrop"
        style={{ zIndex }}
        onMouseDown={(e) => {
          if (e.target === e.currentTarget) onClose();
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            e.stopPropagation();
            onClose();
            return;
          }
          if (e.key !== "Tab" || !ref.current) return;
          const items = Array.from(ref.current.querySelectorAll<HTMLElement>(FOCUSABLE));
          if (items.length === 0) return;
          const first = items[0];
          const last = items[items.length - 1];
          if (e.shiftKey && document.activeElement === first) {
            e.preventDefault();
            last.focus();
          } else if (!e.shiftKey && document.activeElement === last) {
            e.preventDefault();
            first.focus();
          }
        }}
      >
        <div ref={ref} className={`edit-dialog${className ? ` ${className}` : ""}`} role={role} aria-modal="true" aria-labelledby={labelId}>
          {children}
        </div>
      </div>
    </Layer>
  );
}

// DetailsDialog is the one dialog that shows the full content of something over
// the page (#619): a title, a body, and a close button, on the blurred and
// dimmed background of every modal. It closes with the button, with Escape and
// with a tap on the backdrop; focus stays inside it and goes back to where it
// was; the page behind does not scroll and is inert; it takes the height of
// the window and the body scrolls inside, so the title and the close button
// stay in view (#617). Use it instead of expanding a card in place.
// `description` is a line under the title; `className` widens it (a dialog
// that needs more room than the default).
export function DetailsDialog({ title, description, onClose, className, children, footer }: { title: string; description?: string; onClose: () => void; className?: string; children: ReactNode; footer?: ReactNode }) {
  const t = useT();
  const labelId = useId();
  // Read while rendering: the dialog's own effects move the focus into it.
  const [previous] = useState(() => document.activeElement as HTMLElement | null);
  useEffect(() => {
    const overflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.body.style.overflow = overflow;
      previous?.focus?.();
    };
  }, [previous]);
  return (
    <Modal labelId={labelId} onClose={onClose} className={`details-dialog${className ? ` ${className}` : ""}`}>
      <div className="details-head">
        <div>
          <h3 id={labelId}>{title}</h3>
          {description && <p className="details-sub">{description}</p>}
        </div>
        <button type="button" className="node-close" aria-label={t("ui.close")} title={t("ui.close")} onClick={onClose}>
          <svg width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.8" aria-hidden="true" focusable="false">
            <path strokeLinecap="round" d="M5 5l10 10M15 5L5 15" />
          </svg>
        </button>
      </div>
      <div className="details-body">{children}</div>
      {footer && <div className="details-foot">{footer}</div>}
    </Modal>
  );
}

