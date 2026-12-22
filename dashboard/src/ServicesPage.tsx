import { useFeature } from "./features";
import { useT } from "./i18n";
import { AppsPanel } from "./apps";
import { PluginsPage } from "./PluginsPage";
import { StorePage } from "./store";
import { useTab } from "./route";
import { useCan } from "./session";
import { Availability, PageHeader, SegmentedTabs } from "./components";

// ServicesPage is the Services section of the dock: what runs on the mesh for
// you (plugins, and later apps) and the store to get more. Two tabs, in the
// address: #/plugins (installed) and #/plugins/store, the Regulus Store
// (StorePage), which shows what the hub's plugin sources offer. The installed
// tab also holds the Apps panel (AppsPage): Docker, custom apps and the
// lifecycle of an app; the apps store has its own repository (#475) and is
// not in it yet.
export function ServicesPage() {
  const t = useT();
  const tab = useTab();
  const [plugins] = useFeature("plugins");
  const [apps] = useFeature("apps");
  const store = tab === "store";
  // Each half is drawn only for who may use it; a half switched off says so and
  // how to switch it on (UX-3).
  const canPlugins = useCan("plugins.manage");
  const canApps = useCan("apps.manage");
  const canSettings = useCan("settings.view");
  const off = (reason: string) => (
    <Availability
      state="unavailable"
      reason={reason}
      action={canSettings ? <a href="#/settings/features">{t("services.openFeatures")}</a> : <span>{t("services.askAdmin")}</span>}
    />
  );
  return (
    <section aria-labelledby="services-heading">
      <PageHeader
        className="services-header"
        id="services-heading"
        title={t("services.title")}
        subtitle={t("services.subtitle")}
        actions={
          <SegmentedTabs
            kind="links"
            label={t("services.tabs")}
            value={store ? "store" : "installed"}
            items={[
              { id: "installed", label: t("services.tab.installed"), href: "#/plugins" },
              { id: "store", label: t("services.tab.store"), href: "#/plugins/store" },
            ]}
          />
        }
      />
      {store ? (
        <StorePage />
      ) : (
        <>
          {canPlugins && (plugins ? <PluginsPage /> : off(t("services.pluginsOff")))}
          {canApps && (apps ? <AppsPanel /> : off(t("services.appsOff")))}
        </>
      )}
    </section>
  );
}
