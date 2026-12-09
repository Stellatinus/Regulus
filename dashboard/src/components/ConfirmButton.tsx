import { useEffect, useState, type ReactNode } from "react";
import { useT } from "../i18n";

interface ConfirmProps {
  // The button that starts the action; with `icon` it is the accessible name.
  label: string;
  // The tooltip of an icon-only button; `label` when it is missing.
  title?: string;
  // The content of the button instead of the label (an icon).
  icon?: ReactNode;
  // What happens, said before anything happens.
  message: string;
  // The button that does it.
  confirmLabel: string;
  onConfirm: () => void;
  disabled?: boolean;
  danger?: boolean;
  className?: string;
}

// ConfirmButton asks in place before a destructive action: the first click
// shows what will happen with a confirm and a cancel button; focus moves to
// the confirmation, and Escape cancels.
export function ConfirmButton({ label, title, icon, message, confirmLabel, onConfirm, disabled, danger = true, className }: ConfirmProps) {
  const t = useT();
  const [asking, setAsking] = useState(false);
  const [box, setBox] = useState<HTMLDivElement | null>(null);

  useEffect(() => {
    box?.querySelector<HTMLButtonElement>("button")?.focus();
  }, [box]);

  if (!asking) {
    return (
      <button
        type="button"
        className={[danger ? "danger" : "", className ?? ""].join(" ").trim() || undefined}
        disabled={disabled}
        aria-label={icon ? label : undefined}
        title={title ?? (icon ? label : undefined)}
        onClick={() => setAsking(true)}
      >
        {icon ?? label}
      </button>
    );
  }
  return (
    <div
      className="confirm"
      role="group"
      aria-label={label}
      ref={setBox}
      onKeyDown={(e) => {
        if (e.key === "Escape") setAsking(false);
      }}
    >
      <p>{message}</p>
      <button
        type="button"
        className={danger ? "danger solid" : "primary"}
        onClick={() => {
          setAsking(false);
          onConfirm();
        }}
      >
        {confirmLabel}
      </button>
      <button type="button" onClick={() => setAsking(false)}>
        {t("ui.cancel")}
      </button>
    </div>
  );
}
