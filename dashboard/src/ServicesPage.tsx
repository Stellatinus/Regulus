import { useFeature } from "./features";
import { useT } from "./i18n";
import { AppsPanel } from "./apps";
import { PluginsPage } from "./PluginsPage";
import { StorePage } from "./store";
import { useTab } from "./route";
import { SegmentedTabs } from "./components";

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
  return (
    <section aria-labelledby="services-heading">
      <div className="section-header services-header">
        <div>
          <h2 id="services-heading">{t("services.title")}</h2>
          <p>{t("services.subtitle")}</p>
        </div>
        <SegmentedTabs
          kind="links"
          label={t("services.tabs")}
          value={store ? "store" : "installed"}
          items={[
            { id: "installed", label: t("services.tab.installed"), href: "#/plugins" },
            { id: "store", label: t("services.tab.store"), href: "#/plugins/store" },
          ]}
        />
      </div>
      {store ? (
        <StorePage />
      ) : (
        <>
          {plugins ? (
            <PluginsPage />
          ) : (
            <div className="placeholder-pane">
              <p>{t("services.pluginsOff")}</p>
              <a href="#/settings/features">{t("services.openFeatures")}</a>
            </div>
          )}
          {apps && <AppsPanel />}
        </>
      )}
    </section>
  );
}
