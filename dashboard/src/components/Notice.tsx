import type { ReactNode } from "react";

// Notice says how a request ended or what the person should know.
//
//   kind "error"    role="alert" (read at once), red
//   kind "success"  role="status" (read when idle)
//   kind "warn" / "info"  role="status"
//
// `box` draws it as a framed block (V4 .notice); without it, it is a line of text.
export type NoticeKind = "error" | "success" | "warn" | "info";

// `card` draws it with the frame of a Settings card, for a page that has nothing else to show.
//
// `banner` draws the framed message of a thing that is not working or not
// reachable (V4 .offline-banner): red, or amber for kind "warn". The role still
// follows the kind, so a banner that states a fact and is not an alert (the
// notice at the top of an offline node's page) is kind "info": status, red.
export function Notice({ kind, box, card, banner, children }: { kind: NoticeKind; box?: boolean; card?: boolean; banner?: boolean; children: ReactNode }) {
  const role = kind === "error" ? "alert" : "status";
  if (banner) {
    return (
      <div role={role} className={kind === "warn" ? "offline-banner warn" : "offline-banner"}>
        {children}
      </div>
    );
  }
  if (card) {
    return (
      <p role={role} className="settings-card">
        {children}
      </p>
    );
  }
  if (!box) return <p role={role}>{children}</p>;
  const tone = kind === "error" ? "error" : kind === "warn" ? "warn" : kind === "success" ? "ok" : "";
  return (
    <div role={role} className={`notice ${tone}`.trim()}>
      {children}
    </div>
  );
}
