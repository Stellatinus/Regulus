import { Card, SettingRow, Select } from "../components";
import { useT } from "../i18n";
import { useWelcomeMinSeconds, WELCOME_CHOICES } from "../lab";

// LabTab holds the experimental options, kept in this browser (#598).
export function LabTab() {
  const t = useT();
  const [seconds, setSeconds] = useWelcomeMinSeconds();
  return (
    <Card title={t("settings.lab.title")} description={t("settings.lab.desc")}>
      <SettingRow id="lab-welcome" label={t("settings.lab.welcome")} hint={t("settings.lab.welcomeHint")}>
        <Select id="lab-welcome" value={seconds} onChange={(e) => setSeconds(Number(e.target.value))}>
          {WELCOME_CHOICES.map((n) => (
            <option key={n} value={n}>
              {n}
            </option>
          ))}
        </Select>
      </SettingRow>
    </Card>
  );
}
