import { useId, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from "react";
import { useT } from "./i18n";

// One sample of a chart that can be read at a point (#615).
export interface HoverSample {
  // When it was measured, epoch milliseconds.
  at: number;
  // Where it is on the plot: 0 (left) to 1 (right).
  x: number;
  // What it says, with its unit: "12.4 MB/s down, 0.8 MB/s up".
  text: string;
  // One mark per series on that point: y from 0 (top) to 1 (bottom).
  marks: { y: number; color?: string }[];
  // The value is the average of an interval (a bucketed history), not one reading.
  averaged?: boolean;
}

// nearest is the index of the sample whose x is closest to `at` (0 to 1).
export function nearest(samples: HoverSample[], at: number): number {
  let best = 0;
  for (let i = 1; i < samples.length; i++) {
    if (Math.abs(samples[i].x - at) < Math.abs(samples[best].x - at)) best = i;
  }
  return best;
}

// ChartHover is what every chart of the node window shares: a dashed vertical
// line at the point under the pointer (a mouse, or a finger dragged across),
// a mark on each series there, and a label with the value and its time. The
// arrow keys do the same from the keyboard, and the reading is announced to
// screen readers. It draws over its children, which are the plot itself, and
// uses only the samples it is given: no new data, no outside resource.
export function ChartHover({ samples, title, className, children }: { samples: HoverSample[]; title: string; className?: string; children: ReactNode }) {
  const t = useT();
  const hintId = useId();
  const [index, setIndex] = useState<number | null>(null);
  const at = index === null ? null : (samples[Math.min(index, samples.length - 1)] ?? null);

  const fromPointer = (e: PointerEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    if (rect.width <= 0 || samples.length === 0) return;
    setIndex(nearest(samples, Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width))));
  };
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (samples.length === 0) return;
    const last = samples.length - 1;
    const here = index === null ? last + 1 : Math.min(index, last);
    let next: number | null = null;
    if (e.key === "ArrowLeft") next = Math.max(0, here - 1);
    else if (e.key === "ArrowRight") next = Math.min(last, here + 1);
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = last;
    else if (e.key === "Escape" && index !== null) {
      setIndex(null);
      e.preventDefault();
      e.stopPropagation();
      return;
    }
    if (next === null) return;
    e.preventDefault();
    setIndex(next);
  };

  const when = at ? new Date(at.at).toLocaleTimeString() : "";
  const reading = at ? `${when}: ${at.text}${at.averaged ? ` (${t("servers.chart.average")})` : ""}` : "";
  const side = !at ? "" : at.x < 0.25 ? " start" : at.x > 0.75 ? " end" : "";
  return (
    <div
      className={`chart-hover${className ? ` ${className}` : ""}`}
      role="group"
      tabIndex={0}
      aria-label={title}
      aria-describedby={hintId}
      onPointerDown={fromPointer}
      onPointerMove={fromPointer}
      onPointerLeave={() => setIndex(null)}
      onPointerCancel={() => setIndex(null)}
      onKeyDown={onKeyDown}
      onBlur={() => setIndex(null)}
    >
      {children}
      <span id={hintId} className="visually-hidden">
        {t("servers.chart.hint")}
      </span>
      <span className="visually-hidden" aria-live="polite">
        {reading}
      </span>
      {at && (
        <>
          {/* computed: the cursor is at the hovered point */}
          <span className="chart-cursor" style={{ left: `${at.x * 100}%` }} aria-hidden="true" />
          {at.marks.map((m, n) => (
            // computed: the mark sits at the value and takes the series colour
            <span key={n} className="chart-mark" style={{ left: `${at.x * 100}%`, top: `${m.y * 100}%`, ...(m.color ? { background: m.color } : {}) }} aria-hidden="true" />
          ))}
          {/* computed: the tip follows the hovered point */}
          <span className={`chart-tip${side}`} style={{ left: `${at.x * 100}%` }} aria-hidden="true">
            <span className="chart-tip-time">{when}</span>
            <span className="chart-tip-value">{at.text}</span>
            {at.averaged && <span className="chart-tip-note">{t("servers.chart.average")}</span>}
          </span>
        </>
      )}
    </div>
  );
}
