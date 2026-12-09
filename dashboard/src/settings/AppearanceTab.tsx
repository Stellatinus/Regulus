import { Card, ChoiceCard, ChoiceGrid, Field, Hint, Tag, Select } from "../components";
import { LanguageSelect, ThemeSwitch } from "../Appearance";
import { useT, type MessageKey } from "../i18n";

// The themes of design V4. Only the mode (light, dark, system) works; the
// three themes are drawn and marked as not developed (#866).
const THEMES: { id: string; name: MessageKey; desc: MessageKey; bg: string; card: string; accent: string }[] = [
  { id: "regulus-dark", name: "settings.theme.regulus", desc: "settings.theme.regulusDesc", bg: "#0e1014", card: "#161920", accent: "#8b5cf6" },
  { id: "obsidian", name: "settings.theme.obsidian", desc: "settings.theme.obsidianDesc", bg: "#050608", card: "#101218", accent: "#06b6d4" },
  { id: "slate", name: "settings.theme.slate", desc: "settings.theme.slateDesc", bg: "#161b24", card: "#1f2531", accent: "#10b981" },
];

function Mockup({ bg, card, accent }: { bg: string; card: string; accent: string }) {
  return (
    <div className="theme-mockup" style={{ background: bg }} aria-hidden="true">
      <div className="dots">
        <i style={{ background: "#ef4444" }} />
        <i style={{ background: "#f59e0b" }} />
        <i style={{ background: "#10b981" }} />
      </div>
      <div className="panes">
        <div className="pane" style={{ background: card }}>
          <b style={{ width: "60%", background: accent }} />
        </div>
        <div className="pane" style={{ background: card }}>
          <b style={{ width: "45%", background: "rgba(255,255,255,0.22)" }} />
        </div>
      </div>
    </div>
  );
}

// AppearanceTab is "Appearance and language" of Settings, as design V4: the
// theme cards, then language and density. The mode and the language work and
// are kept in this browser; the themes and the density are not developed.
export function AppearanceTab() {
  const t = useT();
  return (
    <>
      <Card
        as="section"
        variant="ruled"
        headingId="theme-heading"
        title={t("settings.theme.title")}
        description={t("settings.theme.cardsDesc")}
        actions={
          <Tag variant="soon" title={t("settings.theme.soonHover")}>
            {t("settings.soon")}
          </Tag>
        }
        stack
      >
        <Field label={t("settings.theme.mode")} hint={t("settings.theme.desc")}>
          <ThemeSwitch />
        </Field>
        <ChoiceGrid label={t("settings.theme.title")}>
          {THEMES.map((th) => (
            <ChoiceCard
              key={th.id}
              name={t(th.name)}
              description={t(th.desc)}
              preview={<Mockup bg={th.bg} card={th.card} accent={th.accent} />}
              selected={th.id === "regulus-dark"}
              disabled
              title={t("settings.theme.soonHover")}
            />
          ))}
        </ChoiceGrid>
      </Card>
      <Card as="section" variant="ruled" headingId="langdensity-heading" title={t("settings.langDensity.title")} description={t("settings.langDensity.desc")}>
        <div className="field-grid">
          <div>
            <label htmlFor="settings-language">{t("settings.language")}</label>
            <LanguageSelect id="settings-language" />
            <Hint>{t("settings.language.hint")}</Hint>
          </div>
          <Field label={t("settings.density")}>
            <span className="field-soon" title={t("settings.density.soonHover")}>
              <Select disabled defaultValue="standard">
                <option value="compact">{t("settings.density.compact")}</option>
                <option value="standard">{t("settings.density.standard")}</option>
                <option value="relaxed">{t("settings.density.relaxed")}</option>
              </Select>
            </span>
          </Field>
        </div>
      </Card>
    </>
  );
}
