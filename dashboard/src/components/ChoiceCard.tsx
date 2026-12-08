import type { ReactNode } from "react";

// ChoiceGrid lays out ChoiceCards in columns (V4 .theme-cards-grid): three on
// a wide screen, one on a narrow one. `columns` 2 is for two options.
export function ChoiceGrid({ columns = 3, label, children }: { columns?: 2 | 3; label?: string; children: ReactNode }) {
  return (
    <div className={`choice-grid cols-${columns}`} role="group" aria-label={label}>
      {children}
    </div>
  );
}

// ChoiceCard is one option shown as a card (V4 .choice-card): a theme, a
// channel. `selected` marks the current one; `disabled` makes it unavailable,
// and `title` says why on hover. `preview` is drawn above the name.
export function ChoiceCard({
  name,
  description,
  preview,
  selected,
  disabled,
  title,
  onSelect,
}: {
  name: ReactNode;
  description?: ReactNode;
  preview?: ReactNode;
  selected?: boolean;
  disabled?: boolean;
  title?: string;
  onSelect?: () => void;
}) {
  // A disabled button does not show its title in every browser: the wrapper does.
  return (
    <span className="choice-card-wrap" title={title}>
      <button type="button" className={`choice-card${selected ? " selected" : ""}`} aria-pressed={selected} disabled={disabled} onClick={onSelect}>
        {preview}
        <strong>{name}</strong>
        {description && <span>{description}</span>}
      </button>
    </span>
  );
}
