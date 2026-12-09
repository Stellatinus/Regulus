import { AccountSecurity } from "../AccountPage";
import { Avatar, Button, Card, Field, Notice, ProfileHero, Tag, Input } from "../components";
import { useT } from "../i18n";
import { useSession } from "../session";

// The browser's own time zone: the only one the dashboard can name until a
// user can keep one (#865).
export const browserZone = (): string => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

// AccountTab is "Account and security" of Settings, in the order of design V4:
// the profile head, the personal information, security and two-factor, the
// sessions, then what V4 does not have (API tokens).
export function AccountTab() {
  const t = useT();
  const user = useSession()?.user;
  const username = user?.username ?? "";
  const soon = t("settings.soon.hover");
  return (
    <>
      <ProfileHero
        avatar={<Avatar initials={username.slice(0, 2).toUpperCase()} />}
        name={username}
        badge={<Tag variant="role">{user?.role}</Tag>}
        line={`@${username}`}
        note={t("settings.profile.timezone", { zone: browserZone() })}
        actions={
          <span title={t("settings.profile.photoSoon")}>
            <Button variant="cta" disabled>
              {t("settings.profile.changePhoto")}
            </Button>
          </span>
        }
      />
      <Card
        as="section"
        variant="ruled"
        headingId="profile-heading"
        title={t("settings.profile.title")}
        description={t("settings.profile.desc")}
        actions={
          <Tag variant="soon" title={soon}>
            {t("settings.soon")}
          </Tag>
        }
      >
        <div className="field-grid">
          <Field label={t("settings.profile.first")}>
            <Input disabled title={soon} />
          </Field>
          <Field label={t("settings.profile.last")}>
            <Input disabled title={soon} />
          </Field>
          <Field label={t("settings.profile.email")}>
            <Input type="email" disabled title={soon} />
          </Field>
          <Field label={t("settings.profile.username")}>
            <Input className="mono" value={username} readOnly />
          </Field>
        </div>
        <Notice kind="info" box>
          {t("settings.profile.soonNote")}
        </Notice>
        <div className="card-actions">
          <Button variant="cta" disabled title={soon}>
            {t("settings.profile.save")}
          </Button>
        </div>
      </Card>
      <AccountSecurity />
    </>
  );
}
