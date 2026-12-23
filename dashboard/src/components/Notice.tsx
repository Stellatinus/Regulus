import type { HTMLAttributes, ReactNode } from "react";
import { space, type SpaceProps } from "./Layout";

// Notice says how a request ended or what the person should know.
//
//   kind "error"    role="alert" (read at once), red
//   kind "success"  role="status" (read when idle)
//   kind "warn" / "info"  role="status"
//
// Without a look it is a line of text. The looks:
//
//   box              a framed block (V4 .notice)
//   look "note"      a quiet block beside the content; kind "warn" frames it in amber
//   look "callout"   what must not be missed, such as a secret shown once
//   look "muted"     a grey line
//
// `role` replaces the role of the kind ("note", or "none" for a text that is
// part of the page and must not be announced); `as` picks the element.
export type NoticeKind = "error" | "success" | "warn" | "info";

// `card` draws it with the frame of a Settings card, for a page that has nothing else to show.
export function Notice({
  kind,
  box,
  card,
  look,
  as,
  role: asRole,
  mt,
  mb,
  flush,
  children,
  ...rest
}: Omit<HTMLAttributes<HTMLElement>, "role" | "style" | "className"> &
  SpaceProps & { kind: NoticeKind; box?: boolean; card?: boolean; look?: "note" | "callout" | "muted"; as?: "p" | "div"; role?: "alert" | "status" | "note" | "none"; children: ReactNode }) {
  const role = asRole === "none" ? undefined : (asRole ?? (kind === "error" ? "alert" : "status"));
  const tone = kind === "error" ? "error" : kind === "warn" ? "warn" : kind === "success" ? "ok" : "";
  const className = card ? "settings-card" : look === "note" ? (kind === "warn" ? "note warn" : "note") : look === "callout" ? "callout" : look === "muted" ? "muted" : box ? `notice ${tone}`.trim() : undefined;
  const As = as ?? (box ? "div" : "p");
  const style = space({ mt, mb, flush });
  return (
    <As {...rest} role={role} className={className} style={Object.keys(style).length ? style : undefined}>
      {children}
    </As>
  );
}
