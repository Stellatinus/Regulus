import type { ReactNode } from "react";

// FactList is a list of name and value rows (V4 .facts). `mono` writes the names in
// the monospace font (keys, paths); `prose` writes the values as text, not as data.
//
// `variant="specs"` is the framed panel of the node window (V4 .specs-panel): the
// name on the left in the muted colour, the value on the right in the mono font,
// one row under another. A row can give its value a `tone` (ok, warn or crit
// colour, from the tokens), never a colour of its own.
export interface FactItem {
  name: ReactNode;
  value: ReactNode;
  key?: string;
  tone?: "ok" | "warn" | "crit";
}

export function FactList({ items, mono, prose, variant }: { items: FactItem[]; mono?: boolean; prose?: boolean; variant?: "specs" }) {
  if (variant === "specs") {
    return (
      <div className="specs-panel">
        {items.map((it, i) => (
          <div className="spec-row" key={it.key ?? i}>
            <span className="spec-key">{it.name}</span>
            <span className={it.tone ? `spec-val tone-${it.tone}` : "spec-val"}>{it.value}</span>
          </div>
        ))}
      </div>
    );
  }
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
