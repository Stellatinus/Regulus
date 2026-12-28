import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { PREFS_THEME_EVENT, pushAccountPreferences } from "./prefsSync";

// The colour theme of the dashboard: dark (the design, and the default), light,
// or the system's choice. The choice is saved in this browser. The stylesheet
// reads data-theme on <html>: without it the design's dark theme shows unless
// the system prefers light.
export type Theme = "light" | "dark" | "system";

export const THEMES: Theme[] = ["system", "light", "dark"];

// The visual style (#866, design V4): Regulus Dark is the design; Obsidian OLED and
// Slate are two other dark sets of tokens. They are dark by nature, so choosing one
// makes the mode dark; the light mode has only Regulus. The density multiplies the
// spacing of cards, tables and grids through the --density token. Both are kept in
// this browser (later per user, with the layout).
export type ThemeStyle = "regulus" | "obsidian" | "slate";
export const STYLES: ThemeStyle[] = ["regulus", "obsidian", "slate"];
export type Density = "compact" | "standard" | "relaxed";
export const DENSITIES: Density[] = ["compact", "standard", "relaxed"];

const STORAGE_KEY = "regulus.theme";
const STYLE_KEY = "regulus.style";
const DENSITY_KEY = "regulus.density";

// The design of the dashboard is dark.
export const DEFAULT_THEME: Theme = "dark";

const isTheme = (v: unknown): v is Theme => v === "light" || v === "dark" || v === "system";

export function savedTheme(): Theme {
  try {
    const saved = window.localStorage.getItem(STORAGE_KEY);
    if (isTheme(saved)) return saved;
  } catch {
    // no storage
  }
  return DEFAULT_THEME;
}

const read = <T extends string>(key: string, allowed: readonly T[], fallback: T): T => {
  try {
    const saved = window.localStorage.getItem(key);
    if (allowed.includes(saved as T)) return saved as T;
  } catch {
    // no storage
  }
  return fallback;
};
export const savedStyle = (): ThemeStyle => read(STYLE_KEY, STYLES, "regulus");
export const savedDensity = (): Density => read(DENSITY_KEY, DENSITIES, "standard");

// applyTheme sets the attributes the stylesheet reads. A style other than Regulus
// is dark: it sets data-theme="dark" with it, unless the mode is light, where the
// style is not applied.
export function applyTheme(theme: Theme, style: ThemeStyle = "regulus", density: Density = "standard") {
  const root = document.documentElement;
  const styled = style !== "regulus" && theme !== "light";
  if (styled) root.setAttribute("data-theme", "dark");
  else if (theme === "system") root.removeAttribute("data-theme");
  else root.setAttribute("data-theme", theme);
  if (styled) root.setAttribute("data-style", style);
  else root.removeAttribute("data-style");
  if (density === "standard") root.removeAttribute("data-density");
  else root.setAttribute("data-density", density);
}

interface ThemeState {
  theme: Theme;
  setTheme: (theme: Theme) => void;
  style: ThemeStyle;
  setStyle: (style: ThemeStyle) => void;
  density: Density;
  setDensity: (density: Density) => void;
}

const keep = (key: string, value: string) => {
  try {
    window.localStorage.setItem(key, value);
  } catch {
    // not saved; the choice still applies to this page
  }
};

const ThemeContext = createContext<ThemeState | null>(null);

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [theme, setThemeState] = useState<Theme>(savedTheme);
  const [style, setStyleState] = useState<ThemeStyle>(savedStyle);
  const [density, setDensityState] = useState<Density>(savedDensity);
  const setTheme = useCallback((next: Theme) => {
    setThemeState(next);
    keep(STORAGE_KEY, next);
    pushAccountPreferences();
  }, []);
  // The two extra styles are dark: picking one while the mode is light makes the mode dark.
  const setStyle = useCallback(
    (next: ThemeStyle) => {
      setStyleState(next);
      keep(STYLE_KEY, next);
      if (next !== "regulus" && theme === "light") setTheme("dark");
      else pushAccountPreferences();
    },
    [theme, setTheme],
  );
  const setDensity = useCallback((next: Density) => {
    setDensityState(next);
    keep(DENSITY_KEY, next);
    pushAccountPreferences();
  }, []);
  useEffect(() => {
    const sync = () => {
      setThemeState(savedTheme());
      setStyleState(savedStyle());
      setDensityState(savedDensity());
    };
    window.addEventListener(PREFS_THEME_EVENT, sync);
    return () => window.removeEventListener(PREFS_THEME_EVENT, sync);
  }, []);
  useEffect(() => applyTheme(theme, style, density), [theme, style, density]);
  const value = useMemo(() => ({ theme, setTheme, style, setStyle, density, setDensity }), [theme, setTheme, style, setStyle, density, setDensity]);
  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

export function useTheme(): ThemeState {
  const ctx = useContext(ThemeContext);
  return ctx ?? { theme: savedTheme(), setTheme: (t) => applyTheme(t), style: savedStyle(), setStyle: () => undefined, density: savedDensity(), setDensity: () => undefined };
}
