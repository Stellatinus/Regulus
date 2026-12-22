import { lazy } from "react";
import { Dashboard } from "../Dashboard";
import { useTab, type Route } from "../route";
import { canOpen } from "../access";
import type { Session } from "../session";
import { adminTabsOf } from "./AdminTabs";

// A page the user has no permission for is not offered in the dock and is not
// opened by its address either: the dashboard opens instead (#621).
// The pages a first visit does not open are loaded when they are needed, so the
// first paint carries the shell and the dashboard only (#602).
const AutomationsPage = lazy(() => import("../AutomationsPage").then((m) => ({ default: m.AutomationsPage })));
const DisksPage = lazy(() => import("../DisksPage").then((m) => ({ default: m.DisksPage })));
const ServersPage = lazy(() => import("../nodes").then((m) => ({ default: m.ServersPage })));
const SettingsPage = lazy(() => import("../SettingsPage").then((m) => ({ default: m.SettingsPage })));
const UsersPage = lazy(() => import("../users").then((m) => ({ default: m.UsersPage })));
const ServicesPage = lazy(() => import("../ServicesPage").then((m) => ({ default: m.ServicesPage })));

export function Page({ route, user }: { route: Route; user: Session["user"] }) {
  const tab = useTab();
  if ((route === "/servers" || route === "/server") && !canOpen(user, "nodes")) route = "/";
  if (route === "/disks" && !canOpen(user, "disks")) route = "/";
  if (route === "/plugins" && !canOpen(user, "services")) route = "/";
  if (route === "/automations" && !canOpen(user, "automations")) route = "/";
  if (route === "/users" && adminTabsOf(user).length === 0) route = "/";
  switch (route) {
    case "/servers":
    case "/server":
      return <ServersPage />;
    case "/disks":
      return <DisksPage user={user} />;
    case "/plugins":
      return <ServicesPage />;
    case "/automations":
      return <AutomationsPage />;
    case "/users":
      return (
        <UsersPage
          part={
            tab === "roles"
              ? "roles"
              : tab === "security"
                ? "security"
                : tab === "activity"
                  ? "activity"
                  : "accounts"
          }
        />
      );
    case "/updates":
      // The mesh updates are a category of Settings.
      return <SettingsPage category="updates" />;
    case "/account":
      // The account page moved into Settings.
      return <SettingsPage category="account" />;
    case "/settings":
      return <SettingsPage />;
    default:
      return <Dashboard />;
  }
}
