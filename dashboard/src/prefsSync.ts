import { fetchAccountPreferences, saveAccountPreferences } from "./api";

// Account preferences synced with the hub database (#1364, ARCH-9, NODE-6),
// using localStorage only as a fast client cache.
export interface AccountPreferences {
  theme?: string;
  language?: string;
  style?: string;
  density?: string;
  node?: {
    level?: string;
    loadAvg?: boolean;
    essentials?: string[];
    levelDefault?: string;
    loadAvgDefault?: boolean;
    essentialsDefault?: string[];
  };
  lab?: {
    welcomeMinSeconds?: number;
  };
  [key: string]: unknown;
}

export const PREFS_THEME_EVENT = "regulus:theme";
export const PREFS_LANGUAGE_EVENT = "regulus:language";

let syncEnabled = false;

export function setPrefsSyncEnabled(enabled: boolean) {
  syncEnabled = enabled;
}

function lsGet(key: string): string | null {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
}

function lsSet(key: string, value: string | null) {
  try {
    if (value === null) window.localStorage.removeItem(key);
    else window.localStorage.setItem(key, value);
  } catch {
    // ignore storage errors
  }
}

export function readCachedPreferences(): AccountPreferences {
  const out: AccountPreferences = {};
  const theme = lsGet("regulus.theme");
  if (theme !== null) out.theme = theme;
  const language = lsGet("regulus.language");
  if (language !== null) out.language = language;
  const style = lsGet("regulus.style");
  if (style !== null) out.style = style;
  const density = lsGet("regulus.density");
  if (density !== null) out.density = density;

  const node: NonNullable<AccountPreferences["node"]> = {};
  const level = lsGet("regulus.node.level");
  if (level !== null) node.level = level;
  const loadAvg = lsGet("regulus.node.loadAvg");
  if (loadAvg === "on" || loadAvg === "off") node.loadAvg = loadAvg === "on";
  const essentials = lsGet("regulus.node.essentials");
  if (essentials !== null) node.essentials = essentials.split(",").filter(Boolean);
  const levelDefault = lsGet("regulus.node.level.default");
  if (levelDefault !== null) node.levelDefault = levelDefault;
  const loadAvgDefault = lsGet("regulus.node.loadAvg.default");
  if (loadAvgDefault === "on" || loadAvgDefault === "off") node.loadAvgDefault = loadAvgDefault === "on";
  const essentialsDefault = lsGet("regulus.node.essentials.default");
  if (essentialsDefault !== null) node.essentialsDefault = essentialsDefault.split(",").filter(Boolean);
  if (Object.keys(node).length > 0) out.node = node;

  const welcome = lsGet("regulus.lab.welcomeMinSeconds");
  if (welcome !== null) {
    const n = Number(welcome);
    if (Number.isFinite(n)) out.lab = { welcomeMinSeconds: n };
  }
  return out;
}

// applyCachedPreferences makes the cache a copy of what the hub holds. What
// the hub does not hold is removed, so a choice cleared in one browser (or left
// by another account) does not stay in this one.
export function applyCachedPreferences(prefs: AccountPreferences) {
  const str = (v: unknown) => (typeof v === "string" ? v : null);
  const flag = (v: unknown) => (typeof v === "boolean" ? (v ? "on" : "off") : null);
  const list = (v: unknown) => (Array.isArray(v) ? v.join(",") : null);
  lsSet("regulus.theme", str(prefs.theme));
  lsSet("regulus.language", str(prefs.language));
  lsSet("regulus.style", str(prefs.style));
  lsSet("regulus.density", str(prefs.density));

  const n: NonNullable<AccountPreferences["node"]> = prefs.node ?? {};
  lsSet("regulus.node.level", str(n.level));
  lsSet("regulus.node.loadAvg", flag(n.loadAvg));
  lsSet("regulus.node.essentials", list(n.essentials));
  lsSet("regulus.node.level.default", str(n.levelDefault));
  lsSet("regulus.node.loadAvg.default", flag(n.loadAvgDefault));
  lsSet("regulus.node.essentials.default", list(n.essentialsDefault));

  const welcome = prefs.lab?.welcomeMinSeconds;
  lsSet("regulus.lab.welcomeMinSeconds", typeof welcome === "number" && Number.isFinite(welcome) ? String(welcome) : null);

  window.dispatchEvent(new Event(PREFS_THEME_EVENT));
  window.dispatchEvent(new Event(PREFS_LANGUAGE_EVENT));
  window.dispatchEvent(new Event("regulus:node-prefs"));
  window.dispatchEvent(new Event("regulus:lab"));
}

export function pushAccountPreferences() {
  if (!syncEnabled) return;
  void saveAccountPreferences(readCachedPreferences()).catch(() => {
    // Ignore transient network errors; localStorage remains the cache.
  });
}

export async function syncAccountPreferences(signal?: AbortSignal) {
  syncEnabled = true;
  try {
    const res = await fetchAccountPreferences(signal);
    if (signal?.aborted) return;
    if (res.preferences && typeof res.preferences === "object") {
      applyCachedPreferences(res.preferences as AccountPreferences);
    } else {
      const cached = readCachedPreferences();
      if (Object.keys(cached).length > 0) {
        await saveAccountPreferences(cached);
      }
    }
  } catch {
    // Ignore if endpoint is unavailable (e.g. older hub or unmocked test).
  }
}
