import type { ReactNode } from "react";

// Field is a label with its control, and a hint under them. The label wraps the
// control, so the two are tied without ids.
export function Field({ label, hint, children }: { label: ReactNode; hint?: ReactNode; children: ReactNode }) {
  return (
    <>
      <label>
        {label}
        {children}
      </label>
      {hint && <p className="hint">{hint}</p>}
    </>
  );
}

// Hint is the small grey text under a control.
export function Hint({ id, children }: { id?: string; children: ReactNode }) {
  return (
    <p id={id} className="hint">
      {children}
    </p>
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
export function Switch({ id, checked, onChange }: { id: string; checked: boolean; onChange: (on: boolean) => void }) {
  return <input id={id} type="checkbox" role="switch" className="switch" checked={checked} onChange={(e) => onChange(e.target.checked)} />;
}

// Choice is one option of a list of options with a checkbox or radio.
export function Choice({ children }: { children: ReactNode }) {
  return <label className="choice">{children}</label>;
}
