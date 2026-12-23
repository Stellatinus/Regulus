import { Availability, Card, Field, Select } from "../components";
import { useT } from "../i18n";
import { browserZone } from "./AccountTab";

// TimezoneTab is the time zone of the user's account. Not developed: the
// screen is drawn so the place exists, locked as alpha (#865). Notifications, quiet
// hours and the update windows will depend on it.
export function TimezoneTab() {
  const t = useT();
  const zone = browserZone();
  return (
    <Card as="section" variant="ruled" headingId="timezone-heading" title={t("settings.tz.title")} description={t("settings.tz.desc")}>
      <Availability state="alpha" reason={t("settings.tz.note")}>
        <Field label={t("settings.tz.field")} hint={t("settings.tz.browser", { zone })}>
          <Select disabled value={zone} options={[{ value: zone, label: zone }]} />
        </Field>
      </Availability>
    </Card>
  );
}
