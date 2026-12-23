import type { ReactNode } from "react";
import { useT } from "../i18n";
import { Tag } from "./Tag";

// Availability says why something the person may use cannot be used now
// (UX-3; what they may not use is not drawn at all, see access.ts).
//
//   state "unavailable"  it is built but off or missing here: `reason` says why
//                        and `action` how to enable it
//   state "alpha"/"beta" it is partly built: the label, `reason`, and its
//                        controls (the children) drawn locked
//
// `inline` is the one line next to a control (point at it with
// aria-describedby={id}); `urgent` reads it at once to a screen reader.
export type AvailabilityState = "unavailable" | "alpha" | "beta";

export interface AvailabilityProps {
  state: AvailabilityState;
  reason: ReactNode;
  action?: ReactNode;
  id?: string;
  inline?: boolean;
  urgent?: boolean;
  children?: ReactNode;
}

export function Availability({ state, reason, action, id, inline, urgent, children }: AvailabilityProps) {
  const t = useT();
  const unavailable = state === "unavailable";
  const body = (
    <>
      <Tag variant={unavailable ? "lock" : "soon"}>{t(`ui.state.${state}`)}</Tag> <span>{reason}</span>
      {action && <> {action}</>}
    </>
  );
  if (inline) {
    return (
      <span id={id} className="availability-inline" role={urgent ? "alert" : undefined}>
        {body}
      </span>
    );
  }
  return (
    <>
      <div id={id} className={`notice ${unavailable ? "warn " : ""}availability`} role={urgent ? "alert" : undefined}>
        {body}
      </div>
      {children && (
        <fieldset className="availability-locked" disabled>
          {children}
        </fieldset>
      )}
    </>
  );
}
