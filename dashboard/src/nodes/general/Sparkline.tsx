import { ChartHover, type HoverSample } from "../../ChartHover";

// Sparkline is the design's renderSparklineSvg: a smooth line over a faded
// area on a 220 x 48 canvas, values 0 to 100. An agent that is not sending is
// drawn flat and grey.
export function Sparkline({ values, color, gradientId, online, samples, title }: { values: number[]; color: string; gradientId: string; online: boolean; samples: { at: number; text: string }[]; title: string }) {
  const pts = online && values.length > 0 ? values : [0, 0, 0, 0, 0, 0, 0, 0, 0, 0];
  const w = 220;
  const h = 48;
  const padTop = 6;
  const padBottom = 4;
  const stepX = w / Math.max(1, pts.length - 1);
  const coords = pts.map((v, i) => {
    const clamped = Math.max(0, Math.min(100, v));
    return { x: Number((i * stepX).toFixed(1)), y: Number((h - padBottom - (clamped / 100) * (h - padTop - padBottom)).toFixed(1)) };
  });
  let line = `M ${coords[0].x} ${coords[0].y}`;
  for (let i = 1; i < coords.length; i++) {
    const prev = coords[i - 1];
    const curr = coords[i];
    const mid = ((prev.x + curr.x) / 2).toFixed(1);
    line += ` C ${mid} ${prev.y}, ${mid} ${curr.y}, ${curr.x} ${curr.y}`;
  }
  const last = coords[coords.length - 1];
  const area = `${line} L ${last.x} ${h} L 0 ${h} Z`;
  const stroke = online ? color : "rgba(255,255,255,0.2)";
  // The same geometry as the line, as fractions of the box, for the point under the pointer.
  const hover: HoverSample[] = online
    ? samples.slice(0, coords.length).map((s, i) => ({ at: s.at, text: s.text, x: coords.length > 1 ? i / (coords.length - 1) : 0, marks: [{ y: coords[i].y / h, color: stroke }] }))
    : [];
  return (
    <ChartHover samples={hover} title={title} className="sparkline-plot">
    <svg className="sparkline-svg" viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" aria-hidden="true" focusable="false">
      <defs>
        <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
          {/* computed: the colour is the stroke given by the card */}
          <stop offset="0%" style={{ stopColor: stroke }} stopOpacity="0.32" />
          {/* computed: the colour is the stroke given by the card */}
          <stop offset="100%" style={{ stopColor: stroke }} stopOpacity="0.01" />
        </linearGradient>
      </defs>
      <line x1="0" y1="16" x2={w} y2="16" stroke="var(--line)" strokeDasharray="3 3" />
      <line x1="0" y1="32" x2={w} y2="32" stroke="var(--line)" strokeDasharray="3 3" />
      <path d={area} fill={`url(#${gradientId})`} />
      {/* computed: the colour is the stroke given by the card */}
      <path d={line} fill="none" style={{ stroke }} strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
      {online && <circle cx={last.x} cy={last.y} r="3" fill={stroke} />}
    </svg>
    </ChartHover>
  );
}
