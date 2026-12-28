import { useCallback, useSyncExternalStore } from "react";
import { pushAccountPreferences } from "./prefsSync";

// Settings > Lab: experimental interface options (#598). They are kept in this
// browser, like the features (#474 would make them a setting of the hub), and
// they can change or go away between versions.
//
// The first one is the minimum time of the welcome animation, in seconds: a
// load that is faster is stretched to it so the first load always feels the
// same; a slower one plays until ready and is never cut short. 0 is off. The
// animation itself is a design of its own (#597): until it exists the value is
// only saved, and welcomeMinMs is what it will read.

export const WELCOME_MIN_SECONDS_MAX = 10;
// What the Lab page offers; the stored value may be any half second inside the bounds.
export const WELCOME_CHOICES = [0, 1, 2, 3, 4, 5, 6, 8, 10] as const;
const KEY = "regulus.lab.welcomeMinSeconds";
const CHANGED = "regulus:lab";

// clampSeconds keeps a value inside 0..WELCOME_MIN_SECONDS_MAX, in steps of half
// a second; anything that is not a number is 0 (off).
export function clampSeconds(v: unknown): number {
  const n = typeof v === "number" ? v : typeof v === "string" && v.trim() !== "" ? Number(v) : NaN;
  if (!Number.isFinite(n) || n <= 0) return 0;
  return Math.min(WELCOME_MIN_SECONDS_MAX, Math.round(n * 2) / 2);
}

function read(): number {
  try {
    const v = window.localStorage.getItem(KEY);
    return v === null ? 0 : clampSeconds(v);
  } catch {
    return 0;
  }
}

function subscribe(callback: () => void) {
  window.addEventListener(CHANGED, callback);
  window.addEventListener("storage", callback);
  return () => {
    window.removeEventListener(CHANGED, callback);
    window.removeEventListener("storage", callback);
  };
}

// useWelcomeMinSeconds is the minimum time in seconds, and the way to set it.
export function useWelcomeMinSeconds(): [number, (seconds: number) => void] {
  const seconds = useSyncExternalStore(subscribe, read, () => 0);
  const set = useCallback((next: number) => {
    try {
      window.localStorage.setItem(KEY, String(clampSeconds(next)));
    } catch {
      // not saved
    }
    window.dispatchEvent(new Event(CHANGED));
    pushAccountPreferences();
  }, []);
  return [seconds, set];
}

// welcomeMinMs is what the welcome animation waits for at least, in
// milliseconds: 0 when it is off, and 0 for a person who asked for reduced
// motion (no stretch by default).
export function welcomeMinMs(): number {
  try {
    if (window.matchMedia?.("(prefers-reduced-motion: reduce)").matches) return 0;
  } catch {
    // no matchMedia
  }
  return read() * 1000;
}
