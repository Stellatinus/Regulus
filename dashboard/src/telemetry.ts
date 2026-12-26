import type { Agent, GpuMetrics, MetricsPoint } from "./api";
import { countedInterfaces } from "./networkInterfaces";
import { missing } from "./limits";

// The four metric cards of the General part of the node window, with the
// thresholds and colours of design v3.2 (buildNodeGeneralTabHtml in
// docs/design-system/regulus-console-v3.2.html): CPU and memory are what the
// "essentials" level holds by default (the person chooses, #613), all of them are "complete", and a card is "urgent" from its threshold.
// The GPU card (#1205) exists for a node that reports a dedicated GPU, and says
// "not reported" for one that cannot tell (#1278); a node without one has none.
export type MetricId = "cpu" | "ram" | "disk" | "net" | "gpu";
export const METRIC_IDS: readonly MetricId[] = ["cpu", "ram", "disk", "net", "gpu"];
// The cards of the Essentials level until the person chooses others (#613).
export const DEFAULT_ESSENTIALS: readonly MetricId[] = ["cpu", "ram"];

export interface MetricCard {
  id: MetricId;
  // True when the agent cannot read this part on its server (#230): the card
  // says so and shows a dash, never a zero.
  unreadable: boolean;
  // True when the agent does not say whether there is anything to measure
  // (the GPU of an older agent): not the same as having none.
  notReported?: boolean;
  // False when there is nothing to show: unreadable, or no report yet.
  available: boolean;
  // The value as a number of percent; null for the traffic, which has no
  // capacity to measure against.
  pct: number | null;
  urgent: boolean;
  color: string;
  // What the sparkline draws: 0 to 100, oldest first.
  history: number[];
  // The report behind each value of history, same order and length, so a point
  // of the sparkline can be read back (#615).
  samples: { at: number; report: MetricsPoint }[];
}

// The design's thresholds: urgent from, and the colour turns amber from (CPU
// and memory only).
export const URGENT_FROM: Record<MetricId, number> = { cpu: 70, ram: 75, disk: 70, net: 75, gpu: 85 };
export const AMBER_FROM = 75;
// The colours are tokens, so the light theme has its own (#639).
export const AMBER = "var(--chart-amber)";
const COLORS: Record<MetricId, string> = { cpu: "var(--chart-cpu)", ram: "var(--chart-ram)", disk: "var(--chart-disk)", net: "var(--chart-net)", gpu: "var(--chart-gpu)" };

// The sparkline is a few dozen points, not the ten minutes of reports.
const SPARK_POINTS = 40;

const percent = (used: number, total: number) => (total > 0 ? (100 * used) / total : 0);

// thin keeps at most SPARK_POINTS values, evenly spread, always the last.
export function thin<T>(values: T[], max = SPARK_POINTS): T[] {
  if (values.length <= max) return values;
  const out: T[] = [];
  for (let i = 0; i < max; i++) out.push(values[Math.round((i * (values.length - 1)) / (max - 1))]);
  return out;
}

// diskPercent is how full the fullest file system is: the design has one
// "Disk" card and Regulus reports file systems, so the card shows the one
// that will run out first.
export function diskPercent(p: MetricsPoint): number | null {
  const full = p.disks.filter((d) => d.total_bytes > 0).map((d) => percent(d.used_bytes, d.total_bytes));
  return full.length === 0 ? null : Math.max(...full);
}

// busiestGpu is the dedicated GPU with the highest utilisation of a report: the
// card has one value, so its name, memory and line are that GPU's (#1205).
export function busiestGpu(p: MetricsPoint): GpuMetrics | null {
  return (p.gpus ?? []).reduce<GpuMetrics | null>((top, g) => (top === null || g.usage_percent > top.usage_percent ? g : top), null);
}

export function gpuUsage(p: MetricsPoint): number | null {
  return busiestGpu(p)?.usage_percent ?? null;
}

// netRates is the received and sent rate of one report, summed over the
// physical interfaces; null until two reports allow a rate.
export function netRates(p: MetricsPoint): { down: number | null; up: number | null } {
  const nics = countedInterfaces(p.networks);
  const sum = (rates: (number | null)[]) => (rates.some((r) => r !== null) ? rates.reduce<number>((s, r) => s + (r ?? 0), 0) : null);
  return { down: sum(nics.map((n) => n.rx_bytes_per_sec)), up: sum(nics.map((n) => n.tx_bytes_per_sec)) };
}

// metricCards builds the cards from a window of reports. A part the agent
// cannot read has a null value and an empty history.
export function metricCards(agent: Agent, points: MetricsPoint[]): MetricCard[] {
  const latest = points.at(-1);
  const ok = (part: Parameters<typeof missing>[0]) => !!latest && !missing(part, agent, latest);
  const unreadable = (part: Parameters<typeof missing>[0]) => missing(part, agent, latest);

  const cpuNow = ok("cpu") ? (latest?.cpu_percent ?? null) : null;
  // Each series is a list of (value, report), thinned together so a value keeps its report.
  type Entry = { v: number; p: MetricsPoint };
  const entries = (list: Entry[]) => thin(list);
  const cpu = cpuNow === null ? [] : entries(points.flatMap((p) => (p.cpu_percent === null ? [] : [{ v: p.cpu_percent, p }])));
  const ramNow = ok("memory") && latest ? percent(latest.memory_used_bytes, latest.memory_total_bytes) : null;
  const ram = ramNow === null ? [] : entries(points.map((p) => ({ v: percent(p.memory_used_bytes, p.memory_total_bytes), p })));
  const diskNow = ok("disks") && latest ? diskPercent(latest) : null;
  const disk = diskNow === null ? [] : entries(points.flatMap((p) => { const v = diskPercent(p); return v === null ? [] : [{ v, p }]; }));

  // The design has a link capacity to measure the traffic against; the hub
  // has none, so the traffic is drawn against the busiest report of the
  // window and is never "urgent".
  const rates = points.map((p) => {
    const r = netRates(p);
    return r.down === null && r.up === null ? null : (r.down ?? 0) + (r.up ?? 0);
  });
  const known = rates.filter((v): v is number => v !== null);
  const top = Math.max(1, ...known);
  const net = ok("network") ? entries(points.flatMap((p, i) => (rates[i] === null ? [] : [{ v: (100 * (rates[i] as number)) / top, p }]))) : [];
  const netAvailable = ok("network") && known.length > 0;

  const card = (id: MetricId, pct: number | null, list: Entry[], part: Parameters<typeof missing>[0] | null, available = pct !== null): MetricCard => ({
    id,
    unreadable: part ? unreadable(part) : false,
    available,
    pct,
    urgent: pct !== null && id !== "net" && pct >= URGENT_FROM[id],
    color: (id === "cpu" || id === "ram") && pct !== null && pct >= AMBER_FROM ? AMBER : COLORS[id],
    history: list.map((e) => e.v),
    samples: list.map((e) => ({ at: Date.parse(e.p.at), report: e.p })),
  });
  const out: MetricCard[] = [
    card("cpu", cpuNow, cpu, "cpu"),
    card("ram", ramNow, ram, "memory"),
    card("disk", diskNow, disk, "disks"),
    card("net", null, net, "network", netAvailable),
  ];
  const gpuNow = latest ? gpuUsage(latest) : null;
  if (gpuNow !== null) {
    const gpu = entries(points.flatMap((p) => { const v = gpuUsage(p); return v === null ? [] : [{ v, p }]; }));
    out.push(card("gpu", gpuNow, gpu, null));
  } else if (latest && !latest.gpus_reported) {
    out.push({ ...card("gpu", null, [], null), notReported: true });
  }
  return out;
}

// "essentials" was called "partial" until #613; nodePrefs reads the old stored value.
export type MetricsMode = "essentials" | "complete" | "urgent";

// essentialsHere is the person's choice as it applies to this node: without the
// cards the node does not have (the GPU), and the default when nothing of the
// choice is left, because a level with no card would show nothing.
export function essentialsHere(cards: MetricCard[], essentials: readonly MetricId[]): readonly MetricId[] {
  const here = essentials.filter((id) => cards.some((c) => c.id === id));
  return here.length > 0 ? here : DEFAULT_ESSENTIALS;
}

// visibleCards applies the three levels: Essentials shows the cards the person
// chose (CPU and memory by default), Complete all of them, Urgent only those
// past their threshold.
export function visibleCards(cards: MetricCard[], mode: MetricsMode, online: boolean, essentials: readonly MetricId[] = DEFAULT_ESSENTIALS): MetricCard[] {
  if (mode === "essentials") {
    const chosen = essentialsHere(cards, essentials);
    return cards.filter((c) => chosen.includes(c.id));
  }
  if (mode === "urgent") return cards.filter((c) => c.urgent && online);
  return cards;
}
