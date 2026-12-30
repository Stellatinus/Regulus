import { useSyncExternalStore } from "react";

// The one place the dashboard writes a moment as text (#865): in the time zone
// of the user's account, or the browser's while the account has none.
let zone = "";
const listeners = new Set<() => void>();

// A zone the hub knows and this browser does not would make every date throw,
// so it counts as no zone.
function usable(z: string): string {
  if (!z) return "";
  try {
    new Intl.DateTimeFormat(undefined, { timeZone: z });
    return z;
  } catch {
    return "";
  }
}

export function setDisplayZone(z: string | undefined) {
  const next = usable(z ?? "");
  if (next === zone) return;
  zone = next;
  listeners.forEach((l) => l());
}

const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => listeners.delete(l);
};

// Renders again when the zone changes.
export const useDisplayZone = () => useSyncExternalStore(subscribe, () => zone);

type Moment = Date | string | number;
const options = () => (zone ? { timeZone: zone } : undefined);

export const formatDateTime = (at: Moment) => new Date(at).toLocaleString(undefined, options());
export const formatDate = (at: Moment) => new Date(at).toLocaleDateString(undefined, options());
export const formatTime = (at: Moment) => new Date(at).toLocaleTimeString(undefined, options());

// Converts today's HH:MM–HH:MM window in sourceZone to the user's effective
// display zone, returning null when sourceZone is empty, invalid, or matches
// the effective display zone.
export function formatWindowInDisplayZone(
  startHHMM: string,
  endHHMM: string,
  sourceZone: string,
): { start: string; end: string; zone: string } | null {
  const src = usable(sourceZone);
  if (!src) return null;
  const target = zone || usable(Intl.DateTimeFormat().resolvedOptions().timeZone || "");
  if (!target || src === target) return null;
  const parse = (s: string): [number, number] | null => {
    const m = /^(\d{2}):(\d{2})$/.exec(s);
    if (!m) return null;
    const h = Number(m[1]);
    const min = Number(m[2]);
    return h >= 0 && h <= 23 && min >= 0 && min <= 59 ? [h, min] : null;
  };
  const s = parse(startHHMM);
  const e = parse(endHHMM);
  if (!s || !e) return null;

  const toTarget = (h: number, min: number): string => {
    const now = new Date();
    const y = now.getUTCFullYear();
    const mo = now.getUTCMonth();
    const d = now.getUTCDate();
    // Estimate UTC instant for (y, mo, d, h, min) in src by measuring src's offset at that UTC wall time.
    const approx = new Date(Date.UTC(y, mo, d, h, min));
    const parts = new Intl.DateTimeFormat("en-US", {
      timeZone: src,
      hour12: false,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
    }).formatToParts(approx);
    const get = (k: string) => Number(parts.find((p) => p.type === k)?.value ?? 0);
    const srcWall = Date.UTC(get("year"), get("month") - 1, get("day"), get("hour") % 24, get("minute"));
    const instant = new Date(approx.getTime() + (approx.getTime() - srcWall));
    return instant.toLocaleTimeString(undefined, { timeZone: target, hour: "2-digit", minute: "2-digit", hour12: false });
  };
  return { start: toTarget(s[0], s[1]), end: toTarget(e[0], e[1]), zone: target };
}
