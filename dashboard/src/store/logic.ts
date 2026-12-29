import { useCallback, useSyncExternalStore } from "react";
import { type StoreCatalog, type StorePlugin, type StoreVersion } from "../api";

// The permission that installs plugins. The store backend (internal/store in
// Regulus) defines it; this is the one place the dashboard names it.
export const STORE_INSTALL_PERMISSION = "plugins.manage";

// The "Downloaded" switch (#534) is remembered in this browser. Off shows the
// whole catalogue, on only what is downloaded on the hub, which is what is
// installed: the hub's API knows no plugin that is downloaded and not installed.
const DOWNLOADED_KEY = "regulus.store.downloaded";

const DOWNLOADED_CHANGED = "regulus:store-downloaded";

function readDownloaded(): boolean {
  try {
    return window.localStorage.getItem(DOWNLOADED_KEY) === "on";
  } catch {
    return false; // no storage
  }
}

export function useDownloaded(): [boolean, (on: boolean) => void] {
  const on = useSyncExternalStore(
    (cb) => {
      window.addEventListener(DOWNLOADED_CHANGED, cb);
      window.addEventListener("storage", cb);
      return () => {
        window.removeEventListener(DOWNLOADED_CHANGED, cb);
        window.removeEventListener("storage", cb);
      };
    },
    readDownloaded,
    () => false,
  );
  const set = useCallback((next: boolean) => {
    try {
      window.localStorage.setItem(DOWNLOADED_KEY, next ? "on" : "off");
    } catch {
      // not saved
    }
    window.dispatchEvent(new Event(DOWNLOADED_CHANGED));
  }, []);
  return [on, set];
}

export type State =
  | { kind: "loading" }
  | { kind: "error"; message: string }
  | { kind: "ready"; data: StoreCatalog };

export const KINDS = ["manager", "integration", "feature"] as const;

export const kindOf = (p: StorePlugin) => (p.kind && (KINDS as readonly string[]).includes(p.kind) ? p.kind : "other");

// The versions a hub may install: they run here and are not yanked.
const installable = (p: StorePlugin) => p.versions.filter((v) => v.compatible && !v.yanked);

// The version offered: the newest the index calls latest if it is installable,
// else the first installable one (the hub lists versions newest first).
export function offered(p: StorePlugin): StoreVersion | undefined {
  const ok = installable(p);
  return ok.find((v) => v.version === p.latest) ?? ok[0];
}

// installChoices returns the version(s) to offer when installing: if both a
// stable version and a newer pre-release (alpha/beta) are compatible, both are
// returned (stable first) so the user can choose; otherwise only the highest
// compatible version is returned.
export function installChoices<T extends { version: string; channel: string; compatible: boolean; yanked: boolean }>(versions: T[]): T[] {
  const ok = versions.filter((v) => v.compatible && !v.yanked);
  if (ok.length === 0) return [];
  const highest = ok[0];
  const stable = ok.find((v) => v.channel === "stable");
  if (stable && stable.version !== highest.version) return [stable, highest];
  return [highest];
}

export const hasUpdate = (p: StorePlugin) => {
  const v = offered(p);
  return !!p.installed && !!v && v.version !== p.installed.version;
};

// What a version needs from the hub, as a list (a plain string is a required
// capability).
export const needsOf = (v?: StoreVersion) =>
  (v?.needs ?? []).map((n) => (typeof n === "string" ? { capability: n, optional: false } : { capability: n.capability, optional: !!n.optional }));

// A version that asks for permissions or needs other capabilities is not
// installed from a card without showing them first (#532): the card's Install
// never skips what the description page shows.
export const needsApproval = (v?: StoreVersion) => !!v && ((v.permissions?.length ?? 0) > 0 || needsOf(v).length > 0);

// The non-optional needs of a version that no installed plugin provides (#518).
export const unmetOf = (v?: StoreVersion) => v?.unmet_needs ?? [];

const splitCapability = (capability: string) => {
  const at = capability.indexOf("@");
  return at < 0 ? { name: capability, major: "" } : { name: capability.slice(0, at), major: capability.slice(at + 1) };
};

// A capability matches when the name and the major version are the same.
export const providesCapability = (provides: string[] | undefined, capability: string) => {
  const want = splitCapability(capability);
  return (provides ?? []).some((x) => {
    const got = splitCapability(x);
    return got.name === want.name && (want.major === "" || got.major === want.major);
  });
};

// The plugins of the catalog that offer what a missing capability needs, so
// the Store page can name them and the administrator installs them first (#518).
export const providersOf = (capability: string, plugins: StorePlugin[]) =>
  plugins.filter((p) => providesCapability(offered(p)?.provides, capability));

export type Action = "install" | "update" | "remove" | "repair" | "rollback" | "pin" | "unpin";

export type Working = { id: string; name: string; action: Action };

export type ActionNotice = { kind: "done" | "error"; text: string };

export class NoAnswer extends Error {}

export const sourceClass = { ok: "connected", error: "offline", expired: "stale" } as const;
