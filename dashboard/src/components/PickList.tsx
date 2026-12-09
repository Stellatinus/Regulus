import { useState } from "react";
import { Button } from "./Button";

// PickList is a list to tick some items from: a search box, shortcuts that tick
// a group at once ("select security", "select all", "clear") and one ticked row
// per item. It holds no data and no text: the page gives the items, the
// selection and every label (the apt card uses it to choose packages, #711).
export interface PickItem {
  id: string;
  // label is what the row says and what the search looks at.
  label: string;
  // detail is a second, quieter text on the row (a version change).
  detail?: string;
  // tone marks a row that matters more (a security update).
  tone?: "security";
  title?: string;
}

export interface PickShortcut {
  label: string;
  // ids are what the shortcut ticks (it replaces the selection).
  ids: string[];
}

export interface PickListProps {
  items: PickItem[];
  selected: ReadonlySet<string>;
  onChange: (next: Set<string>) => void;
  // ariaLabel names the list; searchLabel names the search box.
  ariaLabel: string;
  searchLabel: string;
  shortcuts?: PickShortcut[];
  clearLabel: string;
  // empty is what a search with no match says.
  empty: string;
  disabled?: boolean;
}

export function PickList({ items, selected, onChange, ariaLabel, searchLabel, shortcuts = [], clearLabel, empty, disabled }: PickListProps) {
  const [query, setQuery] = useState("");
  const q = query.trim().toLowerCase();
  const shown = q ? items.filter((i) => i.label.toLowerCase().includes(q)) : items;
  const toggle = (id: string) => {
    const next = new Set(selected);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    onChange(next);
  };
  return (
    <div className="pick-list">
      <div className="pick-list-bar">
        <input
          type="search"
          className="form-input pick-list-search"
          aria-label={searchLabel}
          placeholder={searchLabel}
          value={query}
          disabled={disabled}
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => setQuery(e.target.value)}
        />
        {shortcuts.map((s) => (
          <Button key={s.label} variant="link" disabled={disabled || s.ids.length === 0} onClick={() => onChange(new Set(s.ids))}>
            {s.label}
          </Button>
        ))}
        <Button variant="link" disabled={disabled || selected.size === 0} onClick={() => onChange(new Set())}>
          {clearLabel}
        </Button>
      </div>
      {shown.length === 0 ? (
        <p className="muted">{empty}</p>
      ) : (
        <ul className="pick-list-items" aria-label={ariaLabel}>
          {shown.map((i) => (
            <li key={i.id} className={i.tone === "security" ? "pick-list-item security" : "pick-list-item"}>
              <label className="update-check" title={i.title}>
                <input type="checkbox" checked={selected.has(i.id)} disabled={disabled} onChange={() => toggle(i.id)} />
                <span className="mono">{i.label}</span>
                {i.detail && <span className="muted mono">{i.detail}</span>}
              </label>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
