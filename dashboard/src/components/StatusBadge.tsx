import type { ReactNode } from "react";

// StatusBadge is a state as a coloured dot and a word, never colour alone
// (V4 .status). `state` picks the colour:
//   ok, online, active, on, connected      green
//   warn, stale                             amber
//   failed, revoked, disabled, incompatible red
//   off, offline, never                     grey
//   hub                                     white (the hub's own server)
export type StatusState = "ok" | "online" | "active" | "on" | "connected" | "warn" | "stale" | "failed" | "revoked" | "disabled" | "incompatible" | "off" | "offline" | "never" | "hub";

export function StatusBadge({ state, title, children }: { state: StatusState; title?: string; children: ReactNode }) {
  return (
    <span className={`status ${state}`} title={title}>
      {children}
    </span>
  );
}
