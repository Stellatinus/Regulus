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
//
// `note` is a line of text under a control or in a widget (V4 .note: amber for
// kind "warn"); `callout` is the block that holds something shown once (the
// secret of a new API token). Both keep the role of the kind; `as="div"` is for
// a message that holds more than text (a paragraph, a list).
export function Notice({
  kind,
  box,
  card,
  banner,
  note,
  callout,
  as = "p",
  role: given,
  children,
  ...aria
}: {
  kind: NoticeKind;
  box?: boolean;
  card?: boolean;
  banner?: boolean;
  note?: boolean;
  callout?: boolean;
  as?: "p" | "div";
  // role overrides the one the kind gives: "alert" for an amber note that must be
  // read at once, "none" for a line that is not a status (a plain remark).
  role?: "alert" | "status" | "none";
  children: ReactNode;
  "aria-label"?: string;
  "aria-busy"?: boolean;
}) {
  const role = kind === "error" ? "alert" : "status";
  if (note || callout) {
    const Tag = as;
    const noteRole = given === "none" ? undefined : (given ?? role);
    const cls = callout ? "callout" : kind === "warn" ? "note warn" : "note";
    return (
      <Tag role={noteRole} className={cls} {...aria}>
        {children}
      </Tag>
    );
  }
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
