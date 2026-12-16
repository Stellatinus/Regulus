import { useEffect, useRef, type ReactNode } from "react";
import { Button } from "./Button";
import { icons } from "./icons";

// BentoGrid is the dashboard grid of design V4: twelve columns and rows of a
// fixed height, so a card is 1 or 2 units high (176 px and 368 px) and 4, 6, 8
// or 12 columns wide. Below 760 px every card is a full-width column.
export function BentoGrid({ children }: { children: ReactNode }) {
  return <div className="bento-grid">{children}</div>;
}

// CardMove is the way to move a card without dragging: two buttons in its head,
// one to move it earlier and one to move it later in the order of the grid.
// `focus` says which button the person used, so that the focus stays on the
// moved card's control after the grid is reordered (a button that is disabled
// at an end hands it to the other one).
export interface CardMove {
  earlierLabel: string;
  laterLabel: string;
  onEarlier: () => void;
  onLater: () => void;
  canEarlier: boolean;
  canLater: boolean;
  focus?: "earlier" | "later";
}

function MoveButtons({ move }: { move: CardMove }) {
  const earlier = useRef<HTMLButtonElement>(null);
  const later = useRef<HTMLButtonElement>(null);
  const { focus, canEarlier, canLater } = move;
  useEffect(() => {
    if (!focus) return;
    const wanted = focus === "earlier" ? { button: earlier, can: canEarlier } : { button: later, can: canLater };
    const other = focus === "earlier" ? later : earlier;
    (wanted.can ? wanted.button : other).current?.focus();
  }, [focus, canEarlier, canLater]);
  return (
    <div className="bento-move">
      <Button variant="action" ref={earlier} aria-label={move.earlierLabel} title={move.earlierLabel} disabled={!move.canEarlier} onClick={move.onEarlier}>
        {icons.chevronLeft}
      </Button>
      <Button variant="action" ref={later} aria-label={move.laterLabel} title={move.laterLabel} disabled={!move.canLater} onClick={move.onLater}>
        {icons.chevronRight}
      </Button>
    </div>
  );
}

// BentoCard is one widget in the grid: a head with the app's badge, the title,
// where it comes from and an open link, then the body. `span` is the width in
// columns and `height` the number of units. `move` adds the buttons that move
// the card in the grid (only for those who may edit the layout).
export function BentoCard({
  title,
  source,
  span,
  height,
  color = "var(--accent-mesh)",
  openHref,
  openLabel,
  tools,
  move,
  label,
  children,
}: {
  title: ReactNode;
  source?: ReactNode;
  span: 4 | 6 | 8 | 12;
  height: 1 | 2;
  // The colour of the app's badge.
  color?: string;
  openHref?: string;
  openLabel?: string;
  tools?: ReactNode;
  move?: CardMove;
  label?: string;
  children: ReactNode;
}) {
  return (
    <article className={`bento-card bento-span-${span} bento-h-${height}`} aria-label={label}>
      <header className="bento-head">
        <div className="bento-head-left">
          <span className="app-badge" style={{ color, borderColor: `color-mix(in srgb, ${color} 40%, transparent)`, background: `color-mix(in srgb, ${color} 12%, transparent)` }} aria-hidden="true">
            <svg width="15" height="15" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.8">
              <rect x="3" y="3" width="6" height="6" rx="1.3" />
              <rect x="11" y="3" width="6" height="6" rx="1.3" />
              <rect x="3" y="11" width="6" height="6" rx="1.3" />
              <rect x="11" y="11" width="6" height="6" rx="1.3" />
            </svg>
          </span>
          <div>
            <h3 className="bento-title">{title}</h3>
            {source && <div className="bento-source">{source}</div>}
          </div>
        </div>
        {openHref && openLabel && (
          <a className="open-link" href={openHref}>
            {openLabel}
          </a>
        )}
        {tools}
        {move && <MoveButtons move={move} />}
      </header>
      <div className="widget-body bento-body">{children}</div>
    </article>
  );
}
