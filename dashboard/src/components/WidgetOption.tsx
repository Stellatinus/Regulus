import type { ReactNode } from "react";
import { Switch } from "./Field";

// WidgetGroup is one app's widgets in the picker (V4 .widget-group-head and
// .widget-group-grid): the app's name with a dot of its colour, a word that
// says whether it is available, and its options.
export function WidgetGroup({ name, color, status, children }: { name: ReactNode; color: string; status?: ReactNode; children: ReactNode }) {
  return (
    <div>
      <div className="widget-group-head">
        <span className="widget-group-name">
          <span className="dot-indicator" style={{ background: color }} aria-hidden="true" />
          <strong>{name}</strong>
        </span>
        {status}
      </div>
      <div className="widget-group-grid">{children}</div>
    </div>
  );
}

// WidgetOption is one widget of the picker (V4 .widget-opt-card): its name, what
// it shows and a switch. `locked` makes it unavailable (its app is not installed).
export function WidgetOption({
  id,
  title,
  description,
  enabled,
  locked,
  onToggle,
}: {
  id: string;
  title: ReactNode;
  description: ReactNode;
  enabled: boolean;
  locked?: boolean;
  onToggle: (on: boolean) => void;
}) {
  return (
    <div className={`widget-opt${enabled ? " enabled" : ""}${locked ? " locked" : ""}`}>
      <div>
        <label htmlFor={id} className="widget-opt-title">
          {title}
        </label>
        <p className="widget-opt-desc">{description}</p>
      </div>
      <Switch id={id} checked={enabled && !locked} disabled={locked} onChange={onToggle} />
    </div>
  );
}
