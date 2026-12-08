import type { ReactNode } from "react";

// FactList is a list of name and value rows (V4 .facts). `mono` writes the names in
// the monospace font (keys, paths); `prose` writes the values as text, not as data.
export function FactList({ items, mono, prose }: { items: { name: ReactNode; value: ReactNode; key?: string }[]; mono?: boolean; prose?: boolean }) {
  return (
    <dl className={prose ? "facts prose" : "facts"}>
      {items.map((it, i) => (
        <div key={it.key ?? i}>
          <dt className={mono ? "mono" : undefined}>{it.name}</dt>
          <dd>{it.value}</dd>
        </div>
      ))}
    </dl>
  );
}
