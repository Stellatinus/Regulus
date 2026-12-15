import { Card, ChoiceCard, ChoiceGrid, Field, Select } from "../components";
import { useTheme, type Density, type ThemeStyle } from "../theme";
import { LanguageSelect, ThemeSwitch } from "../Appearance";
import { useT, type MessageKey } from "../i18n";

// The themes of design V4 (#866): Regulus Dark and two more dark sets of tokens.
const THEMES: { id: ThemeStyle; name: MessageKey; desc: MessageKey; bg: string; card: string; accent: string }[] = [
  { id: "regulus", name: "settings.theme.regulus", desc: "settings.theme.regulusDesc", bg: "#0e1014", card: "#161920", accent: "#8b5cf6" },
  { id: "obsidian", name: "settings.theme.obsidian", desc: "settings.theme.obsidianDesc", bg: "#050608", card: "#101218", accent: "#06b6d4" },
  { id: "slate", name: "settings.theme.slate", desc: "settings.theme.slateDesc", bg: "#161b24", card: "#1f2531", accent: "#10b981" },
];

function Mockup({ bg, card, accent }: { bg: string; card: string; accent: string }) {
  return (
    // computed: the colours are those of the theme being drawn
    <div className="theme-mockup" style={{ background: bg }} aria-hidden="true">
      <div className="dots">
        <i />
        <i />
        <i />
      </div>
      <div className="panes">
        {/* computed: the card and accent colours are those of the theme being drawn */}
        <div className="pane" style={{ background: card }}>
          {/* computed: the accent colour is that of the theme being drawn */}
          <b className="w-60" style={{ background: accent }} />
        </div>
        {/* computed: the card colour is that of the theme being drawn */}
        <div className="pane" style={{ background: card }}>
          <b className="w-45 neutral" />
        </div>
      </div>
    </div>
  );
}

// AppearanceTab is "Appearance and language" of Settings, as design V4: the
// theme cards, then language and density. The mode, the theme, the density and
// the language are kept in this browser.
export function AppearanceTab() {
  const t = useT();
  const { style, setStyle, density, setDensity } = useTheme();
  return (
    <>
      <Card
        as="section"
        variant="ruled"
        headingId="theme-heading"
        title={t("settings.theme.title")}
        description={t("settings.theme.cardsDesc")}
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
              selected={th.id === style}
              onSelect={() => setStyle(th.id)}
            />
          ))}
        </ChoiceGrid>
      </Card>
      <Card as="section" variant="ruled" headingId="langdensity-heading" title={t("settings.langDensity.title")} description={t("settings.langDensity.desc")}>
        <div className="field-grid">
          <Field id="settings-language" label={t("settings.language")} hint={t("settings.language.hint")}>
            <LanguageSelect id="settings-language" />
          </Field>
          <Field label={t("settings.density")}>
            <span>
              <Select value={density} onChange={(e) => setDensity(e.target.value as Density)}
                options={[
                  { value: "compact", label: t("settings.density.compact") },
                  { value: "standard", label: t("settings.density.standard") },
                  { value: "relaxed", label: t("settings.density.relaxed") },
                ]}
              />
            </span>
          </Field>
        </div>
      </Card>
    </>
  );
}
