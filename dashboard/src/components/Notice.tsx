import type { ReactNode } from "react";

// Notice says how a request ended or what the person should know.
//
//   kind "error"    role="alert" (read at once), red
//   kind "success"  role="status" (read when idle)
//   kind "warn" / "info"  role="status"
//
// `box` draws it as a framed block (V4 .notice); without it, it is a line of text.
export type NoticeKind = "error" | "success" | "warn" | "info";

export function Notice({ kind, box, children }: { kind: NoticeKind; box?: boolean; children: ReactNode }) {
  const role = kind === "error" ? "alert" : "status";
  if (!box) return <p role={role}>{children}</p>;
  const tone = kind === "error" ? "error" : kind === "warn" ? "warn" : kind === "success" ? "ok" : "";
  return (
    <div role={role} className={`notice ${tone}`.trim()}>
      {children}
    </div>
  );
}
