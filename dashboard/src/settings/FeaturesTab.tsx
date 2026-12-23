import { Availability, Card, SettingRow, Switch } from "../components";
import { FEATURES, useFeature, type Feature } from "../features";
import { useT, type MessageKey } from "../i18n";

const FEATURE_TEXT: Record<Feature, { label: MessageKey; hint: MessageKey }> = {
  plugins: { label: "settings.feature.plugins", hint: "settings.feature.pluginsHint" },
  apps: { label: "settings.feature.apps", hint: "settings.feature.appsHint" },
  automations: { label: "settings.feature.automations", hint: "settings.feature.automationsHint" },
};

function FeatureRow({ feature }: { feature: Feature }) {
  const t = useT();
  const [on, set] = useFeature(feature);
  const id = `feature-${feature}`;
  return (
    <>
      <SettingRow id={id} label={t(FEATURE_TEXT[feature].label)} hint={t(FEATURE_TEXT[feature].hint)}>
        <Switch id={id} checked={on} onChange={set} />
      </SettingRow>
      {!on && <Availability inline state="unavailable" reason={t("settings.feature.off")} />}
    </>
  );
}

// FeaturesTab switches Plugins, Apps and Automations on and off.
export function FeaturesTab() {
  const t = useT();
  return (
    <Card title={t("settings.features")} description={t("settings.features.desc")}>
      {FEATURES.map((f) => (
        <FeatureRow key={f} feature={f} />
      ))}
    </Card>
  );
}
