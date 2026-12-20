import { useSyncExternalStore } from "react";

export type Route = "/" | "/servers" | "/server" | "/disks" | "/plugins" | "/automations" | "/users" | "/updates" | "/account" | "/settings" | "/reset" | "/components";

const known: readonly Route[] = ["/", "/servers", "/disks", "/plugins", "/automations", "/users", "/updates", "/account", "/settings"];

const RESET_PREFIX = "/reset/";
const SERVER_PREFIX = "/servers/";

// Pages with tabs keep the tab in the address: "#/settings/updates",
// "#/users/roles". The page is the first part; tabFromHash is the rest.
const TABBED = ["/settings", "/users", "/plugins"];

function baseOf(path: string): string {
  const base = TABBED.find((b) => path.startsWith(`${b}/`));
  return base ?? path;
}

// tabFromHash returns the tab of a page with tabs ("#/settings/updates" is
// "updates"), or "" for the page's first tab.
export function tabFromHash(hash: string): string {
  const path = hash.replace(/^#/, "");
  const base = TABBED.find((b) => path.startsWith(`${b}/`));
  return base ? decodeURIComponent(path.slice(base.length + 1).split("/")[0]) : "";
}

// routeFromHash maps location.hash ("#/servers") to a page. Hash routes keep
// the hub simple: it serves one index.html and needs no fallback rules.
export function routeFromHash(hash: string): Route {
  const path = baseOf(hash.replace(/^#/, "") || "/");
  if (import.meta.env.DEV && path === "/components") return "/components";
  if (path.startsWith(RESET_PREFIX) && path.length > RESET_PREFIX.length) return "/reset";
  if (path.startsWith(SERVER_PREFIX) && path.length > SERVER_PREFIX.length) return "/server";
  return known.find((r) => r === path) ?? "/";
}

// resetTokenFromHash returns the token of a password reset link
// ("#/reset/<token>"), or "" for any other address. The token is in the
// fragment, so it never reaches the hub's logs or other sites.
export function resetTokenFromHash(hash: string): string {
  const path = hash.replace(/^#/, "");
  return path.startsWith(RESET_PREFIX) ? decodeURIComponent(path.slice(RESET_PREFIX.length)) : "";
}

// serverParts splits "#/servers/<id>/<tab>" into the agent id and the part of
// the node window. The id is encoded, so a "/" inside it is never the tab.
function serverParts(hash: string): { id: string; tab: string } {
  const path = hash.replace(/^#/, "");
  if (!path.startsWith(SERVER_PREFIX)) return { id: "", tab: "" };
  const rest = path.slice(SERVER_PREFIX.length);
  const slash = rest.indexOf("/");
  const id = slash === -1 ? rest : rest.slice(0, slash);
  const tab = slash === -1 ? "" : rest.slice(slash + 1).split("/")[0];
  return id ? { id: decodeURIComponent(id), tab: decodeURIComponent(tab) } : { id: "", tab: "" };
}

// serverIdFromHash returns the agent id of a server page ("#/servers/<id>"),
// or "" for any other address.
export function serverIdFromHash(hash: string): string {
  return serverParts(hash).id;
}

// serverTabFromHash returns the part of a server page ("#/servers/<id>/terminal"
// is "terminal"), or "" for General.
export function serverTabFromHash(hash: string): string {
  return serverParts(hash).tab;
}

// serverHref is the address of the page of one server, or of one of its parts
// ("#/servers/<id>/terminal"; no tab is General).
export const serverHref = (id: string, tab = "") =>
  `#${SERVER_PREFIX}${encodeURIComponent(id)}${tab ? `/${encodeURIComponent(tab)}` : ""}`;

function subscribe(callback: () => void) {
  window.addEventListener("hashchange", callback);
  return () => window.removeEventListener("hashchange", callback);
}

export function useRoute(): Route {
  return routeFromHash(useSyncExternalStore(subscribe, () => window.location.hash));
}

// useTab is the tab of the current page ("" for the first one).
export function useTab(): string {
  return tabFromHash(useSyncExternalStore(subscribe, () => window.location.hash));
}

// useServerTab is the part of the page of one server ("" for General). It is
// empty while the address is another server's, so a window opened from the
// Nodes page always starts at General.
export function useServerTab(id: string): string {
  return useSyncExternalStore(subscribe, () => {
    const hash = window.location.hash;
    return serverIdFromHash(hash) === id ? serverTabFromHash(hash) : "";
  });
}
