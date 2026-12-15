import type { ReactNode } from "react";

// StatusBadge is the one badge of the interface: a short word on a rounded
// background, never colour alone (V4 .status). `variant` picks the shape:
//
//   status (default)  a state as a coloured dot and a word; `state` picks the colour
//   pill              a word on a tinted background; `tone` picks the colour, or
//                     `state` gives both the tone and a dot (a node's connection;
//                     `dot={false}` keeps the tone only)
//   tag               neutral and monospace: a package, a permission, an image;
//                     `tone="warn"` marks a security package
//   role              the colour of a node type (`role` is its id: compute, ...)
//   soft              a quiet neutral label in the text font: a source, a kind (V4 .upd-pill.ok)
//
// State colours (status, and pill with `state`):
//   ok, online, active, on, connected      green
//   warn, stale, incompatible              amber
//   failed, revoked, disabled              red (offline too, on a pill)
//   off, offline, never                    grey (status variant)
//   hub                                    white (the hub's own server)
// `onClick` makes a tag a button (the "N more" of a list).
export type StatusState = "ok" | "online" | "active" | "on" | "connected" | "warn" | "stale" | "failed" | "revoked" | "disabled" | "incompatible" | "off" | "offline" | "never" | "hub";
export type BadgeTone = "ok" | "warn" | "crit" | "mesh" | "apt" | "neutral";

const toneOfState = (s: StatusState): BadgeTone => {
  if (s === "ok" || s === "online" || s === "active" || s === "on" || s === "connected") return "ok";
  if (s === "warn" || s === "stale" || s === "incompatible") return "warn";
  if (s === "failed" || s === "revoked" || s === "disabled" || s === "offline") return "crit";
  return "neutral";
};

type Base = { title?: string; children: ReactNode };
type Props =
  | (Base & { variant?: "status"; state: StatusState })
  | (Base & { variant: "pill"; tone?: BadgeTone; state?: StatusState; dot?: boolean })
  | (Base & { variant: "tag"; tone?: "neutral" | "warn"; as?: "span" | "code"; onClick?: () => void; disabled?: boolean; role?: string })
  | (Base & { variant: "role"; role: string })
  | (Base & { variant: "soft" });

export function StatusBadge(props: Props) {
  const { title, children } = props;
  if (props.variant === "pill") {
    const tone = props.tone ?? (props.state ? toneOfState(props.state) : "neutral");
    const dot = props.state && props.dot !== false ? ` dot${props.state === "connected" ? " live" : ""}` : "";
    return (
      <span className={`badge pill ${tone}${dot}`} title={title}>
        {children}
      </span>
    );
  }
  if (props.variant === "soft") {
    return (
      <span className="badge soft" title={title}>
        {children}
      </span>
    );
  }
  if (props.variant === "tag") {
    const cls = `badge tag${props.tone === "warn" ? " warn" : ""}`;
    if (props.onClick) {
      return (
        <button type="button" className={`${cls} more`} title={title} onClick={props.onClick} disabled={props.disabled}>
          {children}
        </button>
      );
    }
    const Tagged = props.as ?? "span";
    return (
      <Tagged className={cls} title={title} role={props.role}>
        {children}
      </Tagged>
    );
  }
  if (props.variant === "role") {
    return (
      <span className={`badge role role-${props.role}`} title={title}>
        {children}
      </span>
    );
  }
  return (
    <span className={`status ${props.state}`} title={title}>
      {children}
    </span>
  );
}
