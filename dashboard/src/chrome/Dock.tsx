import type { ReactNode } from "react";
import type { Route } from "../route";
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
// needs a permission shows only to those who hold one of them; Automations
// show only while the setting is on.
export function Dock({ user, route }: { user: Session["user"]; route: Route }) {
  const t = useT();
  const [automations] = useFeature("automations");
  const [plugins] = useFeature("plugins");
  const [apps] = useFeature("apps");
  const adminTabs = adminTabsOf(user);
  const adminHref = adminTabs[0]?.href ?? null;

  const items: DockItem[] = [
    { id: "dashboard", href: "#/", label: "nav.dashboard", icon: icons.dashboard, routes: ["/"] },
    { id: "nodes", href: "#/servers", label: "nav.nodes", icon: icons.nodes, routes: ["/servers", "/server"] },
  ];
  if (can(user, "inventory.read")) items.push({ id: "disks", href: "#/disks", label: "nav.disks", icon: icons.disks, routes: ["/disks"] });
  // The Services section is the plugin store and the installed plugins: it
  // needs plugins.manage; a viewer gets no entry for it (#621).
  // The Apps panel is in the same section and needs apps.manage.
  if ((plugins && can(user, "plugins.manage")) || (apps && can(user, "apps.manage"))) items.push({ id: "services", href: "#/plugins", label: "nav.services", icon: icons.services, routes: ["/plugins"] });
  if (automations && can(user, "settings.view")) items.push({ id: "automations", href: "#/automations", label: "nav.automations", icon: icons.automations, routes: ["/automations"] });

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
