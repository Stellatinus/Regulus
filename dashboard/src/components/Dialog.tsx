import { useId, type FormEvent, type ReactNode } from "react";
import { Button, type ButtonVariant } from "./Button";
import { Modal } from "./Modal";
import { Notice } from "./Notice";

// DialogActions is the row of buttons at the bottom of a dialog, or any row of
// buttons that sits right-aligned under some content. `flush` takes the top
// margin away, for a row that is part of a header or a table cell.
export function DialogActions({ flush, children }: { flush?: boolean; children: ReactNode }) {
  return <div className={`dialog-actions${flush ? " flush" : ""}`}>{children}</div>;
}

// Dialog is the one question or form over the page, built on Modal (the focus
// trap, Escape, the inert page stay there): a title, an optional description,
// the content, an error line, and the row of Cancel and the main button.
//
//   onSubmit       the content is a <form>; the main button submits it
//   onConfirm      no form: the main button only calls this
//   busy           a request is running: the main button is disabled
//   error          how the request ended, above the buttons (a string is shown
//                  as an error Notice; a node is shown as it is)
//   danger         the main button is a destructive one ("solid" for the
//                  confirmed look); `submitVariant` sets any other look
//   focusCancel    the focus starts on Cancel, not on the first control: for a
//                  question that must not be one stray Enter away from yes
//   footer         the buttons when Cancel and one main button are not enough
//                  (they replace the default row)
//
// The text of the buttons comes from the caller (English and Italian live in
// the messages, not here). The caller closes the dialog on success and in
// `onClose`, which Cancel, Escape and a click outside all call.
export interface DialogProps {
  title: string;
  description?: ReactNode;
  onClose: () => void;
  onSubmit?: (e: FormEvent) => void;
  onConfirm?: () => void;
  busy?: boolean;
  error?: ReactNode;
  submitLabel?: ReactNode;
  cancelLabel?: ReactNode;
  submitDisabled?: boolean;
  submitVariant?: ButtonVariant;
  submitClassName?: string;
  danger?: boolean | "solid";
  footer?: ReactNode;
  focusCancel?: boolean;
  className?: string;
  role?: "dialog" | "alertdialog";
  zIndex?: number;
  noValidate?: boolean;
  children?: ReactNode;
}

export function Dialog({
  title,
  description,
  onClose,
  onSubmit,
  onConfirm,
  busy,
  error,
  submitLabel,
  cancelLabel,
  submitDisabled,
  submitVariant,
  submitClassName,
  danger,
  footer,
  focusCancel,
  className,
  role,
  zIndex,
  noValidate,
  children,
}: DialogProps) {
  const labelId = useId();
  const variant: ButtonVariant = submitVariant ?? (danger === "solid" ? "danger-solid" : danger ? "danger" : "default");
  const inner = (
    <>
      <h3 id={labelId}>{title}</h3>
      {description && <p>{description}</p>}
      {children}
      {error && (typeof error === "string" ? <Notice kind="error">{error}</Notice> : error)}
      {footer ? (
        <DialogActions>{footer}</DialogActions>
      ) : (
        <DialogActions>
          {cancelLabel && (
            <Button onClick={onClose} data-autofocus={focusCancel ? "" : undefined}>
              {cancelLabel}
            </Button>
          )}
          {submitLabel && (
            <Button variant={variant} className={submitClassName} type={onSubmit ? "submit" : "button"} busy={busy} disabled={submitDisabled} onClick={onSubmit ? undefined : onConfirm}>
              {submitLabel}
            </Button>
          )}
        </DialogActions>
      )}
    </>
  );
  return (
    <Modal labelId={labelId} onClose={onClose} className={className} role={role} zIndex={zIndex}>
      {onSubmit ? (
        <form
          noValidate={noValidate}
          onSubmit={(e) => {
            e.preventDefault();
            onSubmit(e);
          }}
        >
          {inner}
        </form>
      ) : (
        inner
      )}
    </Modal>
  );
}
