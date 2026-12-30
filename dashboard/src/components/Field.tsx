import { createContext, useContext, useId, type ReactNode } from "react";
import { space } from "./Layout";

// What a Field tells its control: the id the label points at, the ids of the
// hint and the error to describe it with, and its state. Input, Select and
// Textarea (Controls.tsx) read it, so a page never repeats an id/htmlFor pair.
interface FieldState {
  id: string;
  describedBy?: string;
  invalid: boolean;
  required: boolean;
}
const FieldContext = createContext<FieldState | null>(null);

// useFieldControl is what a control reads from the Field around it (null
// outside a Field).
export function useFieldControl(): FieldState | null {
  return useContext(FieldContext);
}

// Field is a label, its control, and under them a hint and an error (V4
// .form-field). The control is a child: an Input, a Select or a Textarea. The
// label points at it by id, and the hint and the error describe it
// (aria-describedby), so the accessible name is the label text exactly.
//
//   layout    stack: the label above the control; inline: the label beside it
//   id        the control's id (and `<id>-hint`, `<id>-error`); generated if omitted
//   required  marks the label and sets `required` on the control
export function Field({
  label,
  hint,
  error,
  required,
  layout = "stack",
  labelCase = "upper",
  id,
  className,
  children,
}: {
  label: ReactNode;
  hint?: ReactNode;
  error?: ReactNode;
  required?: boolean;
  layout?: "stack" | "inline";
  labelCase?: "upper" | "preserve";
  id?: string;
  className?: string;
  children: ReactNode;
}) {
  const generated = useId();
  const base = id ?? generated;
  const hintId = `${base}-hint`;
  const errorId = `${base}-error`;
  const describedBy = [hint ? hintId : "", error ? errorId : ""].filter(Boolean).join(" ") || undefined;
  const cls = ["form-field", layout === "inline" ? "form-field-inline" : "", className ?? ""].filter(Boolean).join(" ");
  const labelCls = labelCase === "preserve" ? "form-label form-label-preserve" : "form-label";
  return (
    <div className={cls}>
      <label className={labelCls} htmlFor={base} data-required={required ? "" : undefined}>
        {label}
      </label>
      <FieldContext.Provider value={{ id: base, describedBy, invalid: !!error, required: !!required }}>{children}</FieldContext.Provider>
      {hint && <Hint id={hintId}>{hint}</Hint>}
      {error && (
        <p id={errorId} role="alert" className="form-error">
          {error}
        </p>
      )}
    </div>
  );
}

// FormGrid lays Fields out in two columns (V4 .form-grid-2); one column on a
// narrow screen.
export function FormGrid({ children }: { children: ReactNode }) {
  return <div className="form-grid-2">{children}</div>;
}

// Hint is a quiet line of text.
//
//   (no variant)    the grey line under a control (.hint)
//   "section"       the grey line that introduces or closes a block of the Store (.store-note)
//   "fine"          the small, faint line inside a card or a dialog (.store-note-inline)
//
// `mono` for an id or an address, `busy` while what it says is still running.
export function Hint({
  id,
  flush,
  mt,
  as: As = "p",
  role,
  variant,
  mono,
  busy,
  children,
}: {
  id?: string;
  flush?: boolean;
  mt?: number;
  as?: "p" | "span" | "div";
  role?: "status" | "note";
  variant?: "section" | "fine";
  mono?: boolean;
  busy?: boolean;
  children: ReactNode;
}) {
  const look = variant === "section" ? "store-note" : variant === "fine" ? "store-note-inline" : "hint";
  const style = space({ mt, flush });
  return (
    <As id={id} role={role} aria-busy={busy || undefined} className={mono ? `mono ${look}` : look} style={Object.keys(style).length ? style : undefined}>
      {children}
    </As>
  );
}

// SettingRow is a row of a Settings card: a name and what it does at the left,
// its control (a switch, a select) at the right. Give `id` the id of the control.
export function SettingRow({ id, label, hint, children }: { id: string; label: ReactNode; hint?: ReactNode; children: ReactNode }) {
  return (
    <div className="settings-row">
      <div>
        <label htmlFor={id}>{label}</label>
        {hint && <p>{hint}</p>}
      </div>
      {children}
    </div>
  );
}

// Switch is the on/off control of a SettingRow.
//
// `disabled` makes it unavailable and `title` says why on hover. A disabled
// input shows no title in every browser, so a title goes on a wrapper. `label`
// names a switch that has no SettingRow label next to it. `tone` "ok" draws it green when
// on (V4 .switch-toggle, the on/off of a list row); the default is the mesh colour of Settings.
export function Switch({
  id,
  checked,
  onChange,
  disabled,
  title,
  label,
  tone,
}: {
  id: string;
  checked: boolean;
  onChange: (on: boolean) => void;
  disabled?: boolean;
  title?: string;
  label?: string;
  tone?: "ok";
}) {
  const input = <input id={id} type="checkbox" role="switch" className={tone ? `switch tone-${tone}` : "switch"} checked={checked} disabled={disabled} aria-label={label} onChange={(e) => onChange(e.target.checked)} />;
  return title ? (
    <span className="switch-wrap" title={title}>
      {input}
    </span>
  ) : (
    input
  );
}
