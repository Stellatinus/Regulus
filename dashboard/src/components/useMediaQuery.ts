import { useSyncExternalStore } from "react";

// useMediaQuery follows a CSS media query. Without matchMedia (tests, old
// browsers) it answers false: the wide layout.
export function useMediaQuery(query: string): boolean {
  return useSyncExternalStore(
    (onChange) => {
      if (typeof window.matchMedia !== "function") return () => {};
      const mql = window.matchMedia(query);
      mql.addEventListener("change", onChange);
      return () => mql.removeEventListener("change", onChange);
    },
    () => (typeof window.matchMedia === "function" ? window.matchMedia(query).matches : false),
    () => false,
  );
}

// NARROW matches the width where tables become cards (components/Table.css).
export const NARROW = "(max-width: 48rem)";
