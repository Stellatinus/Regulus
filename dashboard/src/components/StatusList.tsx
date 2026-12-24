import type { ReactNode } from "react";
import { Hint } from "./Field";
import { StatusBadge, type BadgeTone } from "./StatusBadge";

// StatusList is a list of lines that each start with a word on a tinted badge (never colour
// alone): the checks of a dry run, the history of runs. `details` are quiet lines under one.
export interface StatusItem {
  key: string | number;
  tone: BadgeTone;
  word: string;
  children: ReactNode;
  details?: string[];
}

export function StatusList({ items }: { items: StatusItem[] }) {
  return (
    <ul className="status-list">
      {items.map((i) => (
        <li key={i.key}>
          <StatusBadge variant="pill" tone={i.tone}>
            {i.word}
          </StatusBadge>
          <span className="status-list-text">
            <span>{i.children}</span>
            {i.details?.map((d, j) => (
              <Hint as="span" key={j}>
                {d}
              </Hint>
            ))}
          </span>
        </li>
      ))}
    </ul>
  );
}
