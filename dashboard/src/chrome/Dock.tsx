import type { ReactNode } from "react";
import type { Route } from "../route";
import { canOpen } from "../access";
import { can } from "../api";
import { useFeature } from "../features";
import { useT, type MessageKey } from "../i18n";
import type { Session } from "../session";
import { icons } from "../components";
import { adminTabsOf } from "./AdminTabs";

interface DockItem {
  id: string;
  href: string;
  label: MessageKey;
  icon: ReactNode;
  routes: Route[];
}

// Dock is the floating bar at the bottom with the sections. A section that
// needs a permission is drawn only for those who hold one of them (access.ts);
// a feature switched off has no entry (decision #474) and Settings, Features
// says so to an administrator.
export function Dock({ user, route }: { user: Session["user"]; route: Route }) {
  const t = useT();
  const [automations] = useFeature("automations");
  const [plugins] = useFeature("plugins");
  const [apps] = useFeature("apps");
  const adminTabs = adminTabsOf(user);
  const adminHref = adminTabs[0]?.href ?? null;

  const items: DockItem[] = [
    { id: "dashboard", href: "#/", label: "nav.dashboard", icon: icons.dashboard, routes: ["/"] },
  ];
  if (canOpen(user, "nodes")) items.push({ id: "nodes", href: "#/servers", label: "nav.nodes", icon: icons.nodes, routes: ["/servers", "/server"] });
  if (canOpen(user, "disks")) items.push({ id: "disks", href: "#/disks", label: "nav.disks", icon: icons.disks, routes: ["/disks"] });
  // Services holds the plugins (plugins.manage) and the apps (apps.manage).
  if ((plugins && can(user, "plugins.manage")) || (apps && can(user, "apps.manage"))) items.push({ id: "services", href: "#/plugins", label: "nav.services", icon: icons.services, routes: ["/plugins"] });
  if (automations && canOpen(user, "automations")) items.push({ id: "automations", href: "#/automations", label: "nav.automations", icon: icons.automations, routes: ["/automations"] });

  return (
    <nav className="bottom-dock-nav" aria-label={t("nav.main")}>
      <div className="floating-dock">
        {items.map((item) => (
          <a key={item.id} className="dock-item" href={item.href} aria-current={item.routes.includes(route) ? "page" : undefined} title={t(item.label)}>
            {item.icon}
            <span className="dock-label">{t(item.label)}</span>
          </a>
        ))}
        {adminHref && (
          <>
            <span className="dock-divider" aria-hidden="true" />
            <a className="dock-item" href={adminHref} aria-current={route === "/users" ? "page" : undefined} title={t("nav.admin")}>
              {icons.admin}
              <span className="dock-label">{t("nav.admin")}</span>
            </a>
          </>
        )}
      </div>
    </nav>
  );
}
