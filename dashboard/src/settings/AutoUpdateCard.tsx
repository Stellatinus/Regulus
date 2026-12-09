import { Card, Field, Notice, SettingRow, Switch, Tag, Select } from "../components";
import { useT, type MessageKey } from "../i18n";

// AutoUpdateCard is the card of Mesh updates for what the operating system
// updates by itself: the apt packages and the system (Ubuntu). It looks like
// the card of Regulus's own updates but has no channel and no separate
// download: it applies automatically, after a delay, and checks at an interval.
//
// It is NOT developed: the hub does not run this schedule yet, so every
// control is drawn and disabled (#868). It will be built into the hub and not
// into an automation, so an automation cannot conflict with it.
type Kind = "apt" | "system";

const TEXT: Record<Kind, { title: MessageKey; desc: MessageKey; apply: MessageKey; applyHint: MessageKey }> = {
  apt: { title: "settings.auto.apt.title", desc: "settings.auto.apt.desc", apply: "settings.auto.apt.apply", applyHint: "settings.auto.apt.applyHint" },
  system: { title: "settings.auto.system.title", desc: "settings.auto.system.desc", apply: "settings.auto.system.apply", applyHint: "settings.auto.system.applyHint" },
};

export function AutoUpdateCard({ kind }: { kind: Kind }) {
  const t = useT();
  const x = TEXT[kind];
  const soon = t("settings.auto.soonHover");
  return (
    <Card
      as="section"
      variant="ruled"
      stack
      headingId={`auto-${kind}-heading`}
      title={t(x.title)}
      description={t(x.desc)}
      actions={
        <Tag variant="soon" title={soon}>
          {t("settings.soon")}
        </Tag>
      }
    >
      <Notice kind="info" box>
        {t("settings.auto.note")}
      </Notice>
      <SettingRow id={`auto-${kind}-apply`} label={t(x.apply)} hint={t(x.applyHint)}>
        <Switch id={`auto-${kind}-apply`} checked={false} disabled title={soon} onChange={() => undefined} />
      </SettingRow>
      <div className="field-grid">
        <Field label={t("settings.auto.check")} hint={t("settings.auto.checkHint")}>
          <span className="field-soon" title={soon}>
            <Select disabled defaultValue="24h"
              options={[
                { value: "1h", label: t("settings.auto.every1h") },
                { value: "6h", label: t("settings.auto.every6h") },
                { value: "24h", label: t("settings.auto.every24h") },
              ]}
            />
          </span>
        </Field>
        <Field label={t("settings.auto.delay")} hint={t("settings.auto.delayHint")}>
          <span className="field-soon" title={soon}>
            <Select disabled defaultValue="1d"
              options={[
                { value: "now", label: t("settings.auto.delayNow") },
                { value: "1d", label: t("settings.auto.delay1d") },
                { value: "3d", label: t("settings.auto.delay3d") },
                { value: "7d", label: t("settings.auto.delay7d") },
              ]}
            />
          </span>
        </Field>
      </div>
    </Card>
  );
}
