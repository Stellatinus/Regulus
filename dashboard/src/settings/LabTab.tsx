import { can } from "../api";
import { ApiReference } from "../ApiReference";
import { Card, SettingRow, Select } from "../components";
import { useT } from "../i18n";
import { useWelcomeMinSeconds, WELCOME_CHOICES } from "../lab";
import { useSession } from "../session";

// LabTab holds the experimental options, kept in this browser (#598), and
// developer tools such as the API reference (#1422).
export function LabTab() {
  const t = useT();
  const user = useSession()?.user;
  const [seconds, setSeconds] = useWelcomeMinSeconds();
  return (
    <>
      <Card variant="ruled" headingId="lab-heading" title={t("settings.lab.title")} description={t("settings.lab.desc")}>
        <SettingRow id="lab-welcome" label={t("settings.lab.welcome")} hint={t("settings.lab.welcomeHint")}>
          <Select id="lab-welcome" value={seconds} onChange={(e) => setSeconds(Number(e.target.value))}
            options={[
              ...WELCOME_CHOICES.map((n) => ({ value: n, label: n })),
            ]}
          />
        </SettingRow>
      </Card>
      {can(user, "tokens.create") && <ApiReference />}
    </>
  );
}
