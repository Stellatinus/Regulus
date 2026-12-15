import { useSyncExternalStore } from "react";

// The last good answer of the main reads, kept for the session of the tab in
// sessionStorage, so that a page reload while the hub is down still has
// something to show, marked as old (#903, on top of #692).
//
// Rules (SEC-6, SEC-12, ENG-6, UX-2):
// - Only the keys of LastKey, which are metadata the dashboard already shows: who
//   is signed in, the nodes, the update status, the recent activity. Never a
//   secret (an API token's secret lives in component state only, #417).
// - It is read only when a reading fails and there is nothing on screen to keep;
//   while the hub answers, the answer is what is shown.
// - What is shown from here is marked as old until a real answer replaces it.
// - Gone at sign-out, when the login ends and when another account signs in
//   (forgetLast), and with the tab.
// - An entry over MAX_BYTES, or a storage that refuses it, is not kept: the
//   newcomer is refused, nothing else is evicted.

export type LastKey = "me" | "agents" | "agents-all" | "updates" | "audit";

const PREFIX = "regulus.last.";
// One answer is kept up to this size (the storage of a browser is 5 MB or more).
export const MAX_BYTES = 1024 * 1024;

interface Entry {
  at: string;
  value: unknown;
}

// The keys whose data on screen is an old copy, with when it was read.
let old = new Map<LastKey, string>();
const listeners = new Set<() => void>();
const changed = () => listeners.forEach((l) => l());

const storage = (): Storage | null => {
  try {
    return window.sessionStorage;
  } catch {
    return null; // storage blocked by the browser
  }
};

// rememberLast keeps a good answer and marks that key as fresh again.
export function rememberLast(key: LastKey, value: unknown): void {
  if (old.delete(key)) {
    old = new Map(old);
    changed();
  }
  try {
    const text = JSON.stringify({ at: new Date().toISOString(), value } satisfies Entry);
    if (text.length > MAX_BYTES) {
      storage()?.removeItem(PREFIX + key);
      return;
    }
    storage()?.setItem(PREFIX + key, text);
  } catch {
    // full or blocked: the page works the same, without the copy
  }
}

// recallLast returns the last good answer of a key and marks it as old, or
// undefined when there is none. Call it only when a reading failed.
export function recallLast<T>(key: LastKey): T | undefined {
  try {
    const raw = storage()?.getItem(PREFIX + key);
    if (!raw) return undefined;
    const entry = JSON.parse(raw) as Entry;
    if (typeof entry?.at !== "string" || !("value" in entry)) return undefined;
    old = new Map(old).set(key, entry.at);
    changed();
    return entry.value as T;
  } catch {
    return undefined;
  }
}

// stopMarkingOld is called when the stream to the hub is up again: the hub
// answers, every reader reads again (the servers, the updates and the lists on
// the next reading), and a copy whose reader is no longer on screen must not
// keep the notice up for ever.
export function stopMarkingOld(): void {
  if (old.size > 0) {
    old = new Map();
    changed();
  }
}

// forgetLast drops every saved answer: at sign-out, when the login ends, and
// before another account signs in.
export function forgetLast(): void {
  try {
    const s = storage();
    if (s) {
      for (const k of Object.keys(s)) if (k.startsWith(PREFIX)) s.removeItem(k);
    }
  } catch {
    // nothing to drop
  }
  stopMarkingOld();
}

const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => void listeners.delete(l);
};

// useOldSince is when the oldest copy on screen was read (ISO), or null when
// everything shown is fresh.
export function useOldSince(): string | null {
  const m = useSyncExternalStore(subscribe, () => old);
  let since: string | null = null;
  for (const at of m.values()) if (since === null || at < since) since = at;
  return since;
}
