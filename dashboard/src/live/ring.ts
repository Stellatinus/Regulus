import type { MetricsPoint } from "../api";

// How many reports are kept per agent; the hub keeps the same.
export const MAX_POINTS = 3600;

// A window of a series: the reports and when each was taken (epoch ms).
export interface SeriesWindow {
  points: MetricsPoint[];
  times: number[];
}

// PointRing holds the recent reports of one agent, ordered by time, in a ring
// buffer: adding a report newer than the last one costs the same however long
// the series is, and the oldest beyond the capacity are overwritten. It is
// mutable; version changes whenever its content does.
export class PointRing {
  private items: MetricsPoint[] = [];
  private stamps: number[] = [];
  // Index of the oldest report once the ring is full.
  private head = 0;
  private cache: { version: number; windowMs: number; value: SeriesWindow } | null = null;
  version = 0;

  constructor(readonly capacity = MAX_POINTS) {}

  get size(): number {
    return this.items.length;
  }

  private index(i: number): number {
    return (this.head + i) % this.items.length;
  }

  timeAt(i: number): number {
    return this.stamps[this.index(i)];
  }

  pointAt(i: number): MetricsPoint {
    return this.items[this.index(i)];
  }

  get last(): MetricsPoint | undefined {
    return this.size === 0 ? undefined : this.pointAt(this.size - 1);
  }

  get lastTime(): number {
    return this.size === 0 ? -Infinity : this.timeAt(this.size - 1);
  }

  // indexOf returns the first index whose time is at least t (size if none).
  private indexOf(t: number): number {
    let lo = 0;
    let hi = this.size;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (this.timeAt(mid) < t) lo = mid + 1;
      else hi = mid;
    }
    return lo;
  }

  private append(point: MetricsPoint, t: number) {
    if (this.items.length < this.capacity) {
      this.items.push(point);
      this.stamps.push(t);
    } else {
      this.items[this.head] = point;
      this.stamps[this.head] = t;
      this.head = (this.head + 1) % this.capacity;
    }
  }

  // add puts reports into the series, dropping repeats (a report can arrive
  // both from the history and from the stream) and reports without a valid
  // time. It tells whether anything changed. Reports newer than the last take
  // the fast path; an older one that is missing rebuilds the ring.
  add(incoming: MetricsPoint[]): boolean {
    let changed = false;
    const late: { p: MetricsPoint; t: number }[] = [];
    for (const p of incoming) {
      const t = Date.parse(p.at);
      if (Number.isNaN(t)) continue;
      if (t > this.lastTime) {
        this.append(p, t);
        changed = true;
      } else {
        const i = this.indexOf(t);
        if (i >= this.size || this.timeAt(i) !== t) late.push({ p, t });
      }
    }
    if (late.length > 0) {
      const all: { p: MetricsPoint; t: number }[] = [];
      for (let i = 0; i < this.size; i++) all.push({ p: this.pointAt(i), t: this.timeAt(i) });
      const seen = new Set(all.map((e) => e.t));
      for (const e of late) {
        if (!seen.has(e.t)) {
          seen.add(e.t);
          all.push(e);
        }
      }
      all.sort((a, b) => a.t - b.t);
      const kept = all.slice(Math.max(0, all.length - this.capacity));
      this.items = kept.map((e) => e.p);
      this.stamps = kept.map((e) => e.t);
      this.head = 0;
      changed = true;
    }
    if (changed) this.version++;
    return changed;
  }

  // window returns the reports of the last windowMs milliseconds up to the
  // newest one. Its cost depends on the window, not on the whole series, and
  // the result is kept until the series changes, so callers can memoise on it.
  window(windowMs: number): SeriesWindow {
    const c = this.cache;
    if (c && c.version === this.version && c.windowMs === windowMs) return c.value;
    const points: MetricsPoint[] = [];
    const times: number[] = [];
    for (let i = this.indexOf(this.lastTime - windowMs); i < this.size; i++) {
      points.push(this.pointAt(i));
      times.push(this.timeAt(i));
    }
    const value = { points, times };
    this.cache = { version: this.version, windowMs, value };
    return value;
  }

  toArray(): MetricsPoint[] {
    return Array.from({ length: this.size }, (_, i) => this.pointAt(i));
  }
}
