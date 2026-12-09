import { Card, SettingRow, Switch, Select } from "../components";
import { useT } from "../i18n";
import { TELEMETRY_LEVELS, useTelemetryDefault } from "../nodePrefs";

// NodeViewCard sets what the telemetry of a node shows when its window opens,
// for every node (#614). The person's own switches in the window win over it.
export function NodeViewCard() {
  const t = useT();
  const [loadAvg, setLoadAvg] = useTelemetryDefault("loadAvg");
  const [level, setLevel] = useTelemetryDefault("level");
  return (
    <Card title={t("settings.nodeView.title")} description={t("settings.nodeView.desc")}>
      <SettingRow id="node-view-loadavg" label={t("settings.nodeView.loadAvg")} hint={t("settings.nodeView.loadAvgHint")}>
        <Switch id="node-view-loadavg" checked={loadAvg} onChange={setLoadAvg} />
      </SettingRow>
      <SettingRow id="node-view-level" label={t("settings.nodeView.level")} hint={t("settings.nodeView.levelHint")}>
        <Select id="node-view-level" value={level} onChange={(e) => setLevel(e.target.value as (typeof TELEMETRY_LEVELS)[number])}>
          {TELEMETRY_LEVELS.map((m) => (
            <option key={m} value={m}>
              {t(`nodes.general.level.${m}`)}
            </option>
          ))}
        </Select>
      </SettingRow>
    </Card>
  );
}
