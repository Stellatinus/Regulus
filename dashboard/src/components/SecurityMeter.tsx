import type { ReactNode } from "react";

// SecurityMeter is the line at the top of the security card (V4
// .security-meter): a dot, what the state is and why, and a control (a
// switch) at the right. `tone` ok is green, warn is amber.
export function SecurityMeter({ tone, title, text, control }: { tone: "ok" | "warn"; title: ReactNode; text?: ReactNode; control?: ReactNode }) {
  return (
    <div className={`security-meter ${tone}`}>
      <span className={`dot-indicator ${tone}`} aria-hidden="true" />
      <div className="security-meter-text">
        <div className="security-meter-title">{title}</div>
        {text && <div className="security-meter-sub">{text}</div>}
      </div>
      {control}
    </div>
  );
}
