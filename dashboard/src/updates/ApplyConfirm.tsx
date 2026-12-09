import { useState, type ReactNode } from "react";
import { useT } from "../i18n";
import { Checkbox, Dialog } from "../components";

// ApplyConfirm is the one confirmation of an update, a dialog opened by the
// button that starts it (#693): what is installed and what follows, the yes to
// a move to a less stable level when there is one (#487), and two buttons.
// Nothing is asked twice: the button that opens it only opens it. The focus
// starts on Cancel, so an update is never one stray Enter away; Escape and a
// click outside cancel too. Used for the hub, for one server and for the group
// of servers.
export function ApplyConfirm({
  title,
  text,
  lowerLabel,
  busy,
  children,
  onConfirm,
  onCancel,
}: {
  title: string;
  text: ReactNode;
  // Set when the update moves to a less stable level: the checkbox that says so
  // is in the dialog and Confirm waits for it.
  lowerLabel?: ReactNode;
  busy?: boolean;
  // What the dialog also shows between the text and the yes: for a group, the
  // servers it covers.
  children?: ReactNode;
  onConfirm: (lowerLevelConfirmed: boolean) => void;
  onCancel: () => void;
}) {
  const t = useT();
  const [lowerOk, setLowerOk] = useState(false);
  const lower = lowerLabel !== undefined;
  return (
    <Dialog
      title={title}
      description={text}
      role="alertdialog"
      focusCancel
      busy={busy}
      submitLabel={t("updates.confirm.confirm")}
      cancelLabel={t("updates.action.cancel")}
      submitDisabled={lower && !lowerOk}
      onClose={onCancel}
      onConfirm={() => onConfirm(lower && lowerOk)}
    >
      {children}
      {lower && <Checkbox variant="choice" checked={lowerOk} onChange={(e) => setLowerOk(e.target.checked)} label={lowerLabel} />}
    </Dialog>
  );
}
