import { useId } from "react";
import { ChartHover, type HoverSample } from "./ChartHover";
import { useT } from "./i18n";

export interface ChartSeries {
  // Name shown in the legend and read by screen readers.
  label: string;
  // One value per time; null leaves a gap.
  values: (number | null)[];
}

interface Props {
  // Description of what the chart shows, for screen readers.
  title: string;
  // When each value was measured, in epoch milliseconds, ascending.
  times: number[];
  series: ChartSeries[];
  // Top of the vertical axis; by default it fits the data.
  max?: number;
  // Smallest top of an axis that fits the data, so that a nearly flat series
  // does not fill the whole height.
  minTop?: number;
  formatValue: (value: number) => string;
  // Only the last windowMs milliseconds are drawn.
  windowMs?: number;
  // Replaces "last N min" under the chart, for ranges of hours and days.
  rangeLabel?: string;
  // The values are averages over a bucket (the hub's ?step= history), not single
  // readings; the label under the pointer says so (#615).
  averaged?: boolean;
}

export const DEFAULT_WINDOW_MS = 10 * 60 * 1000;

// niceMax rounds a value up to 1, 2 or 5 times a power of ten (and at least
// min), so the axis has a readable top.
export function niceMax(value: number, min = 1): number {
  const target = Math.max(value, min);
  const power = 10 ** Math.floor(Math.log10(target));
  for (const step of [1, 2, 5, 10]) {
    if (target <= step * power) return step * power;
  }
  return 10 * power;
}

// firstFrom returns the index of the first time at or after start, or -1. The
// times are ascending, so a binary search keeps a long series cheap.
export function firstFrom(times: number[], start: number): number {
  let lo = 0;
  let hi = times.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (times[mid] < start) lo = mid + 1;
    else hi = mid;
  }
  return lo < times.length ? lo : -1;
}

// paths builds the line and the filled area of one series. Missing values
// split it into separate runs.
export function paths(times: number[], values: (number | null)[], start: number, end: number, max: number) {
  const span = Math.max(end - start, 1);
  const point = (i: number) => `${(((times[i] - start) / span) * 100).toFixed(2)} ${(100 - (Math.min(values[i] as number, max) / max) * 100).toFixed(2)}`;
  let line = "";
  let area = "";
  let run: number[] = [];
  const flush = () => {
    if (run.length > 0) {
      const first = run[0];
      const last = run[run.length - 1];
      line += run.map((i, n) => `${n === 0 ? "M" : "L"}${point(i)}`).join("");
      area += `M${((times[first] - start) / span * 100).toFixed(2)} 100` + run.map((i) => `L${point(i)}`).join("") + `L${((times[last] - start) / span * 100).toFixed(2)} 100Z`;
    }
    run = [];
  };
  values.forEach((v, i) => {
    if (v === null) flush();
    else run.push(i);
  });
  flush();
  return { line, area };
}

// bezierPaths builds V5 Smooth Cubic Bezier line and area paths (#1470).
export function bezierPaths(times: number[], values: (number | null)[], start: number, end: number, max: number) {
  const span = Math.max(end - start, 1);
  const coords = (i: number) => ({
    x: ((times[i] - start) / span) * 100,
    y: 100 - (Math.min(values[i] as number, max) / max) * 100,
  });
  let line = "";
  let area = "";
  let lastPoint: { x: number; y: number } | null = null;
  let run: number[] = [];
  const flush = () => {
    if (run.length > 0) {
      const pts = run.map(coords);
      let seg = `M${pts[0].x.toFixed(2)} ${pts[0].y.toFixed(2)}`;
      for (let i = 0; i < pts.length - 1; i++) {
        const cx = (pts[i].x + pts[i + 1].x) / 2;
        seg += ` C${cx.toFixed(2)} ${pts[i].y.toFixed(2)} ${cx.toFixed(2)} ${pts[i + 1].y.toFixed(2)} ${pts[i + 1].x.toFixed(2)} ${pts[i + 1].y.toFixed(2)}`;
      }
      line += seg;
      area += `${seg} L${pts[pts.length - 1].x.toFixed(2)} 100 L${pts[0].x.toFixed(2)} 100 Z`;
      lastPoint = pts[pts.length - 1];
    }
    run = [];
  };
  values.forEach((v, i) => {
    if (v === null) flush();
    else run.push(i);
  });
  flush();
  return { line, area, lastPoint };
}

// Chart draws time series as Smooth Bezier Glow lines with a gradient fill (#1470).
// Colors come from the --series-N custom properties.
export function Chart({ title, times, series, max, minTop, formatValue, windowMs = DEFAULT_WINDOW_MS, rangeLabel, averaged }: Props) {
  const t = useT();
  const uid = useId().replace(/:/g, "");
  const end = times.length > 0 ? times[times.length - 1] : 0;
  const from = firstFrom(times, end - windowMs);
  if (times.length < 2 || from < 0 || from >= times.length - 1) {
    return <p className="chart-empty">{t("servers.chart.collecting")}</p>;
  }
  // The live widgets already pass only the window; slice only when needed.
  const visibleTimes = from === 0 ? times : times.slice(from);
  const visible = from === 0 ? series : series.map((s) => ({ ...s, values: s.values.slice(from) }));
  const top = max ?? niceMax(Math.max(0, ...visible.flatMap((s) => s.values.filter((v): v is number => v !== null))), minTop);
  const start = end - windowMs;
  const span = Math.max(end - start, 1);
  const samples: HoverSample[] = visibleTimes.map((at, i) => {
    const here = visible.map((s, n) => ({ s, n, v: s.values[i] })).filter((m): m is { s: ChartSeries; n: number; v: number } => m.v !== null);
    return {
      at,
      x: (at - start) / span,
      text: here.length === 1 && visible.length === 1 ? formatValue(here[0].v) : here.map((m) => `${m.s.label}: ${formatValue(m.v)}`).join(", "),
      marks: here.map((m) => ({ y: 1 - Math.min(m.v, top) / top, color: `var(--series-${(m.n % 2) + 1})` })),
      averaged,
    };
  });
  const glowId = `chart-glow-${uid}`;

  return (
    <figure className="chart">
      <ChartHover samples={samples} title={title} className="chart-plot">
        <svg viewBox="0 0 100 100" preserveAspectRatio="none" role="img" aria-label={title}>
          <defs>
            {visible.map((_, n) => (
              <linearGradient key={n} id={`chart-grad-${uid}-${n}`} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor={`var(--series-${(n % 2) + 1})`} stopOpacity="0.34" />
                <stop offset="100%" stopColor={`var(--series-${(n % 2) + 1})`} stopOpacity="0" />
              </linearGradient>
            ))}
            <filter id={glowId} x="-20%" y="-20%" width="140%" height="140%">
              <feGaussianBlur stdDeviation="2.2" result="b" />
              <feMerge>
                <feMergeNode in="b" />
                <feMergeNode in="SourceGraphic" />
              </feMerge>
            </filter>
          </defs>
          {[0, 50, 100].map((y) => (
            <line key={y} className="chart-grid" x1="0" x2="100" y1={y} y2={y} />
          ))}
          {visible.map((s, n) => {
            const d = bezierPaths(visibleTimes, s.values, start, end, top);
            return (
              <g key={s.label} className={`chart-series s${n + 1}`}>
                <path className="chart-area-grad" d={d.area} fill={`url(#chart-grad-${uid}-${n})`} />
                <path className="chart-line" d={d.line} filter={`url(#${glowId})`} />
              </g>
            );
          })}
        </svg>
        <span className="chart-max">{formatValue(top)}</span>
        <span className="chart-min">{formatValue(0)}</span>
      </ChartHover>
      <figcaption>
        <span>{rangeLabel ?? t("servers.chart.lastMinutes", { minutes: Math.round(windowMs / 60000) })}</span>
        {visible.length > 1 &&
          visible.map((s, n) => (
            <span key={s.label} className="chart-legend">
              <i className={`swatch s${n + 1}`} aria-hidden="true" /> {s.label}
            </span>
          ))}
      </figcaption>
    </figure>
  );
}
