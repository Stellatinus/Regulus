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
