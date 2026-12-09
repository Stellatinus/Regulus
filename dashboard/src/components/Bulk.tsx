import { useEffect, useRef, type ReactNode } from "react";
import { Button } from "./Button";

// SelectBox is the tick of one row of a list (a node of the Nodes page). The
// name it gives to a screen reader is the label; nothing is drawn beside it.
// `mixed` is the "some, not all" state of a select-all box.
export function SelectBox({ checked, mixed, label, onChange }: { checked: boolean; mixed?: boolean; label: string; onChange: (checked: boolean) => void }) {
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = mixed === true && !checked;
  }, [mixed, checked]);
  return <input ref={ref} type="checkbox" className="select-box" checked={checked} aria-label={label} onChange={(e) => onChange(e.target.checked)} />;
}

// BulkBar is the strip above a list whose rows can be ticked: the select-all
// box with its text and, while at least one row is ticked, the count, the
// actions of the group (children) and a way to clear the selection. Every text
// comes from the caller.
export function BulkBar({
  label,
  selectAll,
  allChecked,
  someChecked,
  onToggleAll,
  count,
  countText,
  clearText,
  onClear,
  children,
}: {
  // The accessible name of the toolbar of actions.
  label: string;
  selectAll: string;
  allChecked: boolean;
  someChecked: boolean;
  onToggleAll: () => void;
  count: number;
  countText: string;
  clearText: string;
  onClear: () => void;
  children?: ReactNode;
}) {
  return (
    <div className={`bulk-bar${count > 0 ? " active" : ""}`}>
      <label className="bulk-all">
        <SelectBox checked={allChecked} mixed={someChecked} label={selectAll} onChange={onToggleAll} />
        <span>{selectAll}</span>
      </label>
      {count > 0 && (
        <div className="bulk-tools" role="toolbar" aria-label={label}>
          <span className="bulk-count mono" role="status">
            {countText}
          </span>
          <span className="bulk-actions">{children}</span>
          <Button variant="link" onClick={onClear}>
            {clearText}
          </Button>
        </div>
      )}
    </div>
  );
}

// ProgressBar is the bar of one step of a run (V4 .update-progress-box): the
// words say the phase, `percent` how far, and without it the bar only moves
// (nobody measured how far). `tone` failed turns it red.
export function ProgressBar({ label, text, percent, tone = "mesh", message }: { label: string; text: string; percent?: number; tone?: "mesh" | "apt" | "failed"; message?: string }) {
  const failed = tone === "failed";
  return (
    <div className="update-progress-box" role="status" aria-label={label}>
      <div className="update-progress-meta">
        <span>{text}</span>
        {percent !== undefined && <span className="mono">{percent}%</span>}
      </div>
      <div
        className={`progress-track${failed ? " failed" : ""}${percent === undefined ? " indeterminate" : ""}`}
        role="progressbar"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={percent}
      >
        <div className="progress-fill" style={{ ...(percent === undefined ? {} : { width: `${percent}%` }), background: tone === "apt" ? "var(--accent-apt)" : "var(--accent-mesh)" }} />
      </div>
      {message && <p className="update-desc">{message}</p>}
    </div>
  );
}
