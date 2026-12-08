import type { ReactNode } from "react";

// Tag is a small label that says what state a piece of the interface is in.
//
//   soon      the screen is drawn from the design, the feature behind it is not built
//   redesign  the piece works but was not in design V4 and has to be designed again
//   role      a role name next to a person (V4 .master-badge)
//   lock      a setting that is read here and changed elsewhere (V4 .tui-lock-badge)
//
// A Tag never carries data. `title` is the longer explanation shown on hover.
export type TagVariant = "soon" | "redesign" | "role" | "lock";

export function Tag({ variant, title, children }: { variant: TagVariant; title?: string; children: ReactNode }) {
  return (
    <span className={`tag ${variant}`} title={title}>
      {children}
    </span>
  );
}
