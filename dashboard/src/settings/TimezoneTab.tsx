import { Card, Field, Notice, Tag, Select } from "../components";
import { useT } from "../i18n";
import { browserZone } from "./AccountTab";

// TimezoneTab is the time zone of the user's account. Not developed: the
// screen is drawn so the place exists, and says so (#865). Notifications, quiet
// hours and the update windows will depend on it.
export function TimezoneTab() {
  const t = useT();
  const zone = browserZone();
  return (
    <Card
      as="section"
      variant="ruled"
      headingId="timezone-heading"
      title={t("settings.tz.title")}
      description={t("settings.tz.desc")}
      actions={
        <Tag variant="soon" title={t("settings.soon.hover")}>
          {t("settings.soon")}
        </Tag>
      }
    >
      <Notice kind="warn" box>
        {t("settings.tz.note")}
      </Notice>
      <Field label={t("settings.tz.field")} hint={t("settings.tz.browser", { zone })}>
        <span className="field-soon" title={t("settings.soon.hover")}>
          <Select disabled value={zone}
            options={[
              { value: zone, label: zone },
            ]}
          />
        </span>
      </Field>
    </Card>
  );
}
