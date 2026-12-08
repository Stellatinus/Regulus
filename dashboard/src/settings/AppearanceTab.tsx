import { Card } from "../components";
import { LanguageSelect, ThemeSwitch } from "../Appearance";
import { useT } from "../i18n";

// AppearanceTab is the theme and the language, both kept in this browser.
export function AppearanceTab() {
  const t = useT();
  return (
    <>
      <Card title={t("settings.theme")} description={t("settings.theme.desc")}>
        <ThemeSwitch />
      </Card>
      <Card title={<label htmlFor="settings-language">{t("settings.language")}</label>} description={t("settings.language.desc")}>
        <div className="field-narrow">
          <LanguageSelect id="settings-language" />
        </div>
        <p className="hint">{t("settings.language.hint")}</p>
      </Card>
    </>
  );
}
