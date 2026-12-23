import { useEffect, useRef, type FormEvent, type ReactNode } from "react";

// NativeDialog is a form in the browser's own modal dialog (<dialog>). Use it
// only for a question that must sit above everything, even above a window or
// dialog that is already open: it goes in the browser's top layer, whatever the
// z-index of the rest. Otherwise use Dialog. The step-up (#279, #425) is the
// one that needs it; put it in a Layer so it stays usable over an inert page.
//
// Tab and Shift+Tab stay inside it, Escape calls onClose (the caller closes it
// by removing it) and the first input takes the focus when it opens.
export function NativeDialog({ labelledBy, onClose, onSubmit, children }: { labelledBy: string; onClose: () => void; onSubmit: (e: FormEvent) => void; children: ReactNode }) {
  const dialog = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    const d = dialog.current;
    if (!d || d.open) return;
    if (typeof d.showModal === "function") d.showModal();
    else d.setAttribute("open", ""); // no top layer to use (an old browser, jsdom)
    d.querySelector<HTMLInputElement>("input")?.focus();
  }, []);

  return (
    <dialog
      className="modal"
      aria-labelledby={labelledBy}
      ref={dialog}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.stopPropagation();
          onClose();
          return;
        }
        if (e.key !== "Tab" || !dialog.current) return;
        const items = Array.from(dialog.current.querySelectorAll<HTMLElement>("input, select, button")).filter((el) => !(el as HTMLInputElement).disabled);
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
      onCancel={(e) => {
        e.preventDefault(); // Escape: onClose closes it
        onClose();
      }}
    >
      <form onSubmit={onSubmit}>{children}</form>
    </dialog>
  );
}
