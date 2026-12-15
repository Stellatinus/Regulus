import { useEffect, useSyncExternalStore } from "react";
import { fetchProfile, fetchUserProfile, pictureUrl, userPictureUrl, type Profile } from "./api";

// The profiles (first name, last name, email, picture) the dashboard shows
// beside a username: in the account menu, in the avatar of the notch and in
// Admin, Accounts (#900, on top of #864). The hub keeps them apart from the
// account and sends them on their own routes (they are not in /api/auth/me nor
// in GET /api/users), so each one is read once and kept here, for the pages that
// show it; a change made anywhere (Settings, Admin) is published and every
// place that shows that account draws it again. The username stays the handle
// (the audit log, the links); a name is only how a person is shown.

const cache = new Map<string, Profile>();
// Accounts a read was already made for: a refusal or a failure is not asked
// again by every row that is drawn.
const asked = new Set<string>();
const listeners = new Set<() => void>();
let version = 0;
const changed = () => {
  version++;
  listeners.forEach((l) => l());
};

// publishProfile records what the hub said about an account.
export function publishProfile(username: string, profile: Profile): void {
  cache.set(username, profile);
  asked.add(username);
  changed();
}

// dropProfiles forgets every profile: at sign-out, when the login ends and
// before another account signs in.
export function dropProfiles(): void {
  if (cache.size === 0 && asked.size === 0) return;
  cache.clear();
  asked.clear();
  changed();
}

const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => void listeners.delete(l);
};

const looksLikeProfile = (p: unknown): p is Profile =>
  typeof p === "object" && p !== null && typeof (p as Profile).first_name === "string" && typeof (p as Profile).last_name === "string";

// useProfile is the profile of an account, or undefined while it is read, when
// the hub refused it or when there is none. `own` reads it with the route every
// account may use; Admin reads another account's with users.manage.
export function useProfile(username: string | undefined, own: boolean): Profile | undefined {
  useSyncExternalStore(subscribe, () => version);
  useEffect(() => {
    if (!username || asked.has(username)) return;
    asked.add(username);
    const controller = new AbortController();
    (own ? fetchProfile(controller.signal) : fetchUserProfile(username, controller.signal)).then(
      (p) => {
        if (looksLikeProfile(p)) publishProfile(username, p);
      },
      () => undefined, // shown by the username alone, as before the profiles
    );
    return () => {
      controller.abort();
      // A read that was cut short is made again by the next page that needs it.
      if (!cache.has(username)) asked.delete(username);
    };
  }, [username, own]);
  return username ? cache.get(username) : undefined;
}

// The name of a person as the profile gives it, or "" when none is set.
export const profileName = (p: Pick<Profile, "first_name" | "last_name"> | undefined): string =>
  p ? [p.first_name, p.last_name].filter(Boolean).join(" ") : "";

// The name shown for an account: the profile's, or the username.
export const displayName = (username: string, p: Profile | undefined): string => profileName(p) || username;

// The letters of the round avatar when there is no picture.
export const initialsOf = (name: string): string =>
  name
    .split(/\s+/)
    .map((w) => w[0])
    .join("")
    .slice(0, 2)
    .toUpperCase();

// The address of the picture of an account, or undefined when it has none.
export const pictureOf = (username: string, p: Profile | undefined, own: boolean): string | undefined =>
  p?.has_picture ? (own ? pictureUrl(p.picture_version) : userPictureUrl(username, p.picture_version)) : undefined;
