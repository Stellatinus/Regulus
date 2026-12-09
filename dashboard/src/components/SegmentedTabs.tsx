import { useRef, type KeyboardEvent, type ReactNode } from "react";
import { Button } from "./Button";

// SegmentedTabs is the V4 segmented control (.segmented-tabs): a few options in
// one rounded bar, the chosen one marked. `kind` says what the options are:
//
//   links    pages of a section: <nav> of <a href>, the current one has
//            aria-current="page" (Services, Admin)
//   buttons  a choice among a few values: a group of buttons with aria-pressed
//            (the theme switch)
//   tabs     real tabs that switch a panel on the same page: role tablist/tab,
//            aria-selected, one tab stop, arrows and Home/End move and choose
//            (the node window)
//
// `compact` is the small mono size of the top bar (chosen: ink on surface);
// `accent` the violet selected tab of the node window. No text is written here:
// labels and the group's name come as props.
export interface SegmentedItem {
  id: string;
  label: ReactNode;
  // icon is drawn before the label (the node window's tabs).
  icon?: ReactNode;
  // count is a small number or word after the label (.seg-count).
  count?: ReactNode;
  // href is the target of a link tab (kind "links").
  href?: string;
  disabled?: boolean;
}

export interface SegmentedTabsProps {
  kind: "links" | "buttons" | "tabs";
  items: SegmentedItem[];
  value: string;
  onChange?: (id: string) => void;
  // label names the group (aria-label).
  label: string;
  compact?: boolean;
  // accent is the violet selected tab of the node window.
  accent?: boolean;
  className?: string;
}

export function SegmentedTabs({ kind, items, value, onChange, label, compact, accent, className }: SegmentedTabsProps) {
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  const cls = ["segmented-tabs", compact && "compact", accent && "accent", className].filter(Boolean).join(" ");
  const body = (it: SegmentedItem) => (
    <>
      {it.icon}
      <span>{it.label}</span>
      {it.count !== undefined && <span className="seg-count">{it.count}</span>}
    </>
  );

  if (kind === "links") {
    return (
      <nav className={cls} aria-label={label}>
        {items.map((it) => (
          <a key={it.id} className="seg-tab" href={it.href} aria-current={value === it.id ? "page" : undefined}>
            {body(it)}
          </a>
        ))}
      </nav>
    );
  }

  if (kind === "buttons") {
    return (
      <div className={cls} role="group" aria-label={label}>
        {items.map((it) => (
          <Button key={it.id} className="seg-tab" aria-pressed={value === it.id} disabled={it.disabled} onClick={() => onChange?.(it.id)}>
            {body(it)}
          </Button>
        ))}
      </div>
    );
  }

  // The tabs are a roving group: arrows move between them, Home and End go to the ends.
  const onKey = (e: KeyboardEvent, index: number) => {
    const to = e.key === "ArrowRight" ? index + 1 : e.key === "ArrowLeft" ? index - 1 : e.key === "Home" ? 0 : e.key === "End" ? items.length - 1 : null;
    if (to === null) return;
    e.preventDefault();
    const next = (to + items.length) % items.length;
    onChange?.(items[next].id);
    refs.current[next]?.focus();
  };
  return (
    <div className={cls} role="tablist" aria-label={label}>
      {items.map((it, i) => (
        <Button
          key={it.id}
          ref={(el) => {
            refs.current[i] = el;
          }}
          role="tab"
          className="seg-tab"
          aria-selected={value === it.id}
          tabIndex={value === it.id ? 0 : -1}
          disabled={it.disabled}
          onClick={() => onChange?.(it.id)}
          onKeyDown={(e) => onKey(e, i)}
        >
          {body(it)}
        </Button>
      ))}
    </div>
  );
}
