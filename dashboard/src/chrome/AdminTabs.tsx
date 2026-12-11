import { can } from "../api";
import { SegmentedTabs } from "../components";
import { useTab } from "../route";
import { useT, type MessageKey } from "../i18n";
import type { Session } from "../session";

// The pages of the Admin section, for those who may use them: accounts, roles
// and the activity log.
export function adminTabsOf(user: Session["user"]) {
  const tabs: { id: string; href: string; label: MessageKey; allowed: boolean }[] = [
    { id: "", href: "#/users", label: "users.tab.accounts", allowed: can(user, "users.manage") },
    { id: "roles", href: "#/users/roles", label: "users.tab.roles", allowed: can(user, "roles.manage") },
    { id: "security", href: "#/users/security", label: "users.tab.security", allowed: can(user, "users.manage") },
    { id: "activity", href: "#/users/activity", label: "users.tab.activity", allowed: can(user, "audit.read") },
  ];
  return tabs.filter((x) => x.allowed);
}

// AdminTabs switches between the pages of the Admin section. It shows above
// them, only with more than one page to choose from.
export function AdminTabs({ user }: { user: Session["user"] }) {
  const t = useT();
  const tab = useTab();
  const shown = adminTabsOf(user);
  if (shown.length < 2) return null;
  return (
    <div className="admin-tabs">
      <SegmentedTabs kind="links" label={t("nav.admin")} value={tab} items={shown.map((x) => ({ id: x.id, label: t(x.label), href: x.href }))} />
    </div>
  );
}
