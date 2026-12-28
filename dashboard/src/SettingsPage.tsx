import type { ReactNode } from "react";
import { can } from "./api";
import { PageHeader, Tag } from "./components";
import { useT, type MessageKey } from "./i18n";
import { useTab } from "./route";
import { useSession } from "./session";
import { NotificationsSettings } from "./NotificationsSettings";
import { SecuritySettings } from "./SecuritySettings";
import { UpdatesPage } from "./updates";
import { BackupSettings } from "./BackupPage";
import { ApiReference } from "./ApiReference";
import { RemoteAgentsSettings } from "./RemoteAgentsSettings";
import { AccountTab } from "./settings/AccountTab";
import { AppearanceTab } from "./settings/AppearanceTab";
import { InstallTab } from "./settings/InstallTab";
import { TimezoneTab } from "./settings/TimezoneTab";
import { ConfigTab } from "./settings/ConfigTab";
import { DatabaseTab } from "./settings/DatabaseTab";
import { FeaturesTab } from "./settings/FeaturesTab";
import { LabTab } from "./settings/LabTab";
import { NodeViewCard } from "./settings/NodeViewCard";
import { AppsBindCard } from "./settings/AppsBindCard";
import { NetworkSetupCard } from "./settings/NetworkSetupCard";

// SettingsPage is behind "Settings" in the account menu: a list of categories
// on the left and the chosen one on the right (design system V4). The address
// keeps the category: #/settings/<category>.
//
// The categories are the data below (id, group, permission, icon, what it
// renders); each one is a short file in settings/ or the page of its area.
// Personal: account and security, appearance and language, lab. System: the
// features, and what the hub reads from its configuration file today
// (network, database, metrics), which the dashboard cannot edit yet (#483).

type Category = "account" | "timezone" | "appearance" | "lab" | "features" | "network" | "security" | "notifications" | "database" | "metrics" | "backup" | "updates" | "install" | "api";

interface Item {
  id: Category;
  label: MessageKey;
  group: "personal" | "system";
  icon: ReactNode;
  // A category with a permission shows only to those who hold it.
  permission?: string;
  // A category with no screen in design V4: it works and is flagged "to redesign" (#863).
  redesign?: boolean;
  render: () => ReactNode;
}

const svg = (d: ReactNode) => (
  <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.65" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
    {d}
  </svg>
);

const ITEMS: Item[] = [
  { id: "account", label: "settings.cat.account", group: "personal", icon: svg(<><circle cx="10" cy="7" r="3.2" /><path d="M4.2 16.2c1.2-2.6 3.5-3.9 5.8-3.9s4.6 1.3 5.8 3.9" /></>), render: () => <AccountTab /> },
  { id: "api", label: "account.apiReference.title", group: "personal", permission: "tokens.create", icon: svg(<><rect x="3" y="4" width="14" height="12" rx="2" /><path d="M6 8h8M6 11h5" /></>), render: () => <ApiReference /> },
  { id: "timezone", label: "settings.cat.timezone", group: "personal", icon: svg(<><circle cx="10" cy="10" r="6.5" /><path d="M10 6v4.2l2.8 1.6" /></>), render: () => <TimezoneTab /> },
  { id: "appearance", label: "settings.cat.appearance", group: "personal", icon: svg(<><circle cx="10" cy="10" r="6.5" /><path d="M10 3.5a6.5 6.5 0 0 0 0 13V3.5Z" fill="currentColor" fillOpacity="0.25" /></>), render: () => <AppearanceTab /> },
  { id: "lab", label: "settings.cat.lab", group: "personal", redesign: true, icon: svg(<path d="M8 3.5h4M9 3.5v4.2L4.8 15a1.4 1.4 0 0 0 1.2 2h8a1.4 1.4 0 0 0 1.2-2L11 7.7V3.5M6.8 12h6.4" />), render: () => <LabTab /> },
  { id: "features", label: "settings.cat.features", group: "system", redesign: true, permission: "settings.view", icon: svg(<path d="M10 3L16.5 6.75V13.25L10 17L3.5 13.25V6.75L10 3ZM3.5 6.75L10 10.5L16.5 6.75M10 10.5V17" />), render: () => <FeaturesTab /> },
  { id: "network", label: "settings.cat.network", group: "system", permission: "settings.view", icon: svg(<><rect x="3" y="4" width="14" height="12" rx="2" /><path d="M6.5 8.5L9 10.5 6.5 12.5M10.5 12.5h3" /></>), render: () => (
      <>
        <ConfigTab
          title="settings.network.title"
          desc="settings.network.desc"
          keys={[
            ["listen", "settings.key.listen"],
            ["tls_cert, tls_key", "settings.key.tls"],
            ["trusted_proxies", "settings.key.proxies"],
            ["builtin_agent", "settings.key.builtinAgent"],
            ["data_dir", "settings.key.dataDir"],
          ]}
        />
        <NetworkSetupCard />
        <RemoteAgentsSettings />
        <AppsBindCard />
      </>
    ) },
  { id: "security", label: "settings.cat.security", group: "system", redesign: true, permission: "settings.view", icon: svg(<><path d="M10 3l6 2.3v4.4c0 3.6-2.5 6.2-6 7.3-3.5-1.1-6-3.7-6-7.3V5.3L10 3z" /><path d="M7.5 10l1.8 1.8 3.4-3.6" /></>), render: () => <SecuritySettings /> },
  { id: "notifications", label: "settings.cat.notifications", group: "system", redesign: true, permission: "alerts.manage", icon: svg(<><path d="M5 15.5h10l-1.4-2V9a3.6 3.6 0 0 0-7.2 0v4.5L5 15.5z" /><path d="M8.5 17.5h3" /></>), render: () => <NotificationsSettings /> },
  { id: "database", label: "settings.cat.database", group: "system", permission: "settings.view", icon: svg(<><ellipse cx="10" cy="5.5" rx="6" ry="2.4" /><path d="M4 5.5v4.5c0 1.3 2.7 2.4 6 2.4s6-1.1 6-2.4V5.5M4 10v4.5c0 1.3 2.7 2.4 6 2.4s6-1.1 6-2.4V10" /></>), render: () => <DatabaseTab /> },
  { id: "metrics", label: "settings.cat.metrics", group: "system", permission: "settings.view", icon: svg(<path d="M3 13l4-4 3 3 6-6" />), render: () => (
      <>
        <NodeViewCard />
        <ConfigTab
          title="settings.metrics.title"
          desc="settings.metrics.desc"
          keys={[
            ["metrics_interval", "settings.key.interval"],
            ["metrics_budget", "settings.key.budget"],
            ["metrics_retention_1m, metrics_retention_15m", "settings.key.retention"],
            ["prometheus.enabled, prometheus.token", "settings.key.prometheus"],
          ]}
        />
      </>
    ) },
  { id: "backup", label: "settings.cat.backup", group: "system", redesign: true, permission: "backup.create", icon: svg(<><path d="M10 3v9M6.5 8.5L10 12l3.5-3.5" /><path d="M4 13.5v2A1.5 1.5 0 0 0 5.5 17h9a1.5 1.5 0 0 0 1.5-1.5v-2" /></>), render: () => <BackupSettings /> },
  { id: "updates", label: "settings.cat.updates", group: "system", permission: "core.update", icon: svg(<path d="M15.5 10a5.5 5.5 0 1 1-1.6-3.9M15.5 4.5v3h-3" />), render: () => <UpdatesPage /> },
  { id: "install", label: "settings.cat.install", group: "system", permission: "core.update", icon: svg(<><rect x="4" y="3.5" width="12" height="13" rx="2" /><path d="M7.2 8.2l1.4 1.4 2.4-2.6M7.2 13h5.6" /></>), render: () => <InstallTab /> },
];

const isCategory = (v: string): v is Category => ITEMS.some((i) => i.id === v);

export function SettingsPage({ category }: { category?: Category }) {
  const t = useT();
  const session = useSession();
  const tab = useTab();
  const visible = ITEMS.filter((i) => !i.permission || can(session?.user, i.permission));
  const wanted = category ?? (isCategory(tab) ? tab : "account");
  const current = visible.find((i) => i.id === wanted) ?? visible[0];
  const groups: { id: Item["group"]; label: MessageKey }[] = [
    { id: "personal", label: "settings.group.personal" },
    { id: "system", label: "settings.group.system" },
  ];

  return (
    <section aria-labelledby="settings-heading">
      <PageHeader id="settings-heading" title={t("settings.title")} subtitle={t("settings.subtitle")} />
      <div className="settings-shell">
        <nav className="settings-sidebar" aria-label={t("settings.categories")}>
          {groups.map((g) => (
            <div key={g.id}>
              <div className="settings-sidebar-group">{t(g.label)}</div>
              {visible
                .filter((i) => i.group === g.id)
                .map((i) => (
                  <a key={i.id} className="settings-nav-btn" href={`#/settings/${i.id}`} aria-current={current.id === i.id ? "page" : undefined}>
                    {i.icon}
                    <span>{t(i.label)}</span>
                  </a>
                ))}
            </div>
          ))}
        </nav>
        <div className="settings-content">
          {current.redesign && (
            <p className="settings-flag">
              <Tag variant="redesign">{t("settings.redesign")}</Tag>
              {t("settings.redesign.note")}
            </p>
          )}
          {current.render()}
        </div>
      </div>
    </section>
  );
}
