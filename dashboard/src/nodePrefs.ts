import { useCallback, useMemo, useSyncExternalStore } from "react";
import { pushAccountPreferences } from "./prefsSync";
import { DEFAULT_ESSENTIALS, METRIC_IDS, type MetricId, type MetricsMode } from "./telemetry";

// What a person sees of node telemetry, kept in this browser (#614): whether
// the load average row is shown, and the level of the metrics (essentials,
// complete, urgent only) and which cards the Essentials level holds (#613).
// Two values for each:
//
//   - the default, set in Settings > Metrics and telemetry, for every node;
//   - the person's own choice, made with the switches in the node window,
//     which wins over the default and survives a reload.
//
// Setting the default again clears the own choice, so the new default takes
// effect at once instead of hiding behind an old switch. Where it lives is a
// decision of #614 (docs/decisions/dashboard/behaviour/0494-dashboard-front-end-batch-twelve-small-issues-one.md): this browser, like the Automations
// switch and the node types, because a setting for the hub or for an account
// needs the hub to store it and is not designed (#474). localStorage can be
// missing or refuse a write (a private window, blocked data): then the value
// lives for this page only and the switches still work.

export type TelemetryPref = "loadAvg" | "level" | "essentials";
type Value = { loadAvg: boolean; level: MetricsMode; essentials: MetricId[] };

const BUILT_IN: Value = { loadAvg: true, level: "complete", essentials: [...DEFAULT_ESSENTIALS] };
const LEVELS: readonly MetricsMode[] = ["essentials", "complete", "urgent"];

const ownKey = (p: TelemetryPref) => `regulus.node.${p}`;
const defaultKey = (p: TelemetryPref) => `regulus.node.${p}.default`;
const CHANGED = "regulus:node-prefs";

// Used only when storage is not available: the value of this page.
const memory = new Map<string, string>();

function get(key: string): string | null {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return memory.get(key) ?? null;
  }
}

function put(key: string, value: string | null) {
  try {
    if (value === null) window.localStorage.removeItem(key);
    else window.localStorage.setItem(key, value);
  } catch {
    // Not saved: keep it for this page only.
    if (value === null) memory.delete(key);
    else memory.set(key, value);
  }
}

function parse<P extends TelemetryPref>(pref: P, raw: string | null): Value[P] | null {
  if (raw === null) return null;
  if (pref === "loadAvg") return (raw === "on" ? true : raw === "off" ? false : null) as Value[P] | null;
  if (pref === "essentials") {
    // A comma list of card ids, kept in the cards' own order; unknown ids are
    // dropped and an empty list is no choice.
    const ids = METRIC_IDS.filter((id) => raw.split(",").includes(id));
    return (ids.length > 0 ? ids : null) as Value[P] | null;
  }
  // "partial" is the old name of "essentials" (#613): a stored value keeps working.
  const level = raw === "partial" ? "essentials" : raw;
  return (LEVELS.includes(level as MetricsMode) ? level : null) as Value[P] | null;
}

const text = (v: boolean | MetricsMode | MetricId[]) => (typeof v === "boolean" ? (v ? "on" : "off") : Array.isArray(v) ? v.join(",") : v);

function read<P extends TelemetryPref>(pref: P, which: "own" | "default" | "effective"): Value[P] {
  const own = which === "default" ? null : parse(pref, get(ownKey(pref)));
  if (own !== null) return own;
  if (which === "own") return BUILT_IN[pref];
  return parse(pref, get(defaultKey(pref))) ?? BUILT_IN[pref];
}

function subscribe(callback: () => void) {
  window.addEventListener(CHANGED, callback);
  window.addEventListener("storage", callback);
  return () => {
    window.removeEventListener(CHANGED, callback);
    window.removeEventListener("storage", callback);
  };
}

// useTelemetryPref is the value shown in the node window and the way to set the
// person's own choice.
export function useTelemetryPref<P extends TelemetryPref>(pref: P): [Value[P], (next: Value[P]) => void] {
  // The snapshot is text, so a list does not make a new value on every read.
  const raw = useSyncExternalStore(subscribe, () => text(read(pref, "effective")), () => text(BUILT_IN[pref]));
  const value = useMemo(() => parse(pref, raw) ?? BUILT_IN[pref], [pref, raw]);
  const set = useCallback(
    (next: Value[P]) => {
      put(ownKey(pref), text(next));
      window.dispatchEvent(new Event(CHANGED));
      pushAccountPreferences();
    },
    [pref],
  );
  return [value, set];
}

// useTelemetryDefault is the default for every node, as Settings shows it, and
// the way to set it. Setting it clears the person's own choice.
export function useTelemetryDefault<P extends TelemetryPref>(pref: P): [Value[P], (next: Value[P]) => void] {
  const raw = useSyncExternalStore(subscribe, () => text(read(pref, "default")), () => text(BUILT_IN[pref]));
  const value = useMemo(() => parse(pref, raw) ?? BUILT_IN[pref], [pref, raw]);
  const set = useCallback(
    (next: Value[P]) => {
      put(defaultKey(pref), text(next));
      put(ownKey(pref), null);
      window.dispatchEvent(new Event(CHANGED));
      pushAccountPreferences();
    },
    [pref],
  );
  return [value, set];
}

export const TELEMETRY_LEVELS = LEVELS;
