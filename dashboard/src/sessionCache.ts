// Session-scoped cache for the main read-only views (session, nodes, updates,
// recent activity) so a page reload while the hub is down still shows the last
// data received, marked as old (#903). Never stores secrets, and is cleared on
// sign-out or session expiry.

const PREFIX = "regulus.cache.";
const RESTORED_EVENT = "regulus:cache-restored";

let restoredFromCache = false;

export function isUnreachableError(err: unknown): boolean {
  if (typeof err === "object" && err !== null && "status" in err && typeof (err as { status: unknown }).status === "number") {
    const status = (err as { status: number }).status;
    return status === 0 || status === 502 || status === 503 || status === 504;
  }
  return true;
}

export function readSessionCache<T>(key: string): T | null {
  try {
    const raw = window.sessionStorage.getItem(PREFIX + key);
    if (!raw) return null;
    return JSON.parse(raw) as T;
  } catch {
    return null;
  }
}

export function writeSessionCache<T>(key: string, value: T): void {
  try {
    window.sessionStorage.setItem(PREFIX + key, JSON.stringify(value));
  } catch {
    // Ignore storage quota or disabled sessionStorage.
  }
}

export function markRestoredFromCache(): void {
  if (restoredFromCache) return;
  restoredFromCache = true;
  if (typeof window !== "undefined") {
    window.dispatchEvent(new Event(RESTORED_EVENT));
  }
}

export function isRestoredFromCache(): boolean {
  return restoredFromCache;
}

export function onRestoredFromCache(fn: () => void): () => void {
  if (typeof window === "undefined") return () => undefined;
  window.addEventListener(RESTORED_EVENT, fn);
  return () => window.removeEventListener(RESTORED_EVENT, fn);
}

export function clearSessionCache(): void {
  restoredFromCache = false;
  try {
    const keys: string[] = [];
    for (let i = 0; i < window.sessionStorage.length; i++) {
      const k = window.sessionStorage.key(i);
      if (k && k.startsWith(PREFIX)) keys.push(k);
    }
    for (const k of keys) window.sessionStorage.removeItem(k);
  } catch {
    // Ignore disabled sessionStorage.
  }
}
