import { LANGUAGES, useLanguage, useT, type LanguageChoice, type MessageKey } from "./i18n";
import { THEMES, useTheme, type Theme } from "./theme";
import { SegmentedTabs, Select } from "./components";

// The theme and language switches, shown in the top bar and on the Account
// page.

// ThemeSwitch picks light, dark or the system's theme.
export function ThemeSwitch() {
  const t = useT();
  const { theme, setTheme } = useTheme();
  const names: Record<Theme, MessageKey> = { system: "theme.system", light: "theme.light", dark: "theme.dark" };
  return (
    <SegmentedTabs compact kind="buttons" label={t("app.theme")} items={THEMES.map((th) => ({ id: th, label: t(names[th]) }))} value={theme} onChange={(id) => setTheme(id as Theme)} />
  );
}

// LanguageSelect picks English, Italian or the browser's language.
export function LanguageSelect({ id }: { id?: string }) {
  const t = useT();
  const { choice, setLang } = useLanguage();
  return (
    <Select id={id} aria-label={id ? undefined : t("app.language")} value={choice} onChange={(e) => setLang(e.target.value as LanguageChoice)}>
      <option value="auto">{t("app.languageBrowser")}</option>
      {LANGUAGES.map((l) => (
        <option key={l.code} value={l.code} lang={l.code}>
          {l.name}
        </option>
      ))}
    </Select>
  );
}

