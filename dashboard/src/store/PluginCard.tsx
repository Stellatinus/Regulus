import { type StoreProgress, type StorePlugin } from "../api";
import { useLanguage, useT, type MessageKey } from "../i18n";
import { Button } from "../components";
import { StepBar } from "./ActionStatus";
import { UnmetNeeds } from "./ActionConfirm";
import { Action, Working, hasUpdate, kindOf, offered, unmetOf } from "./logic";

// The design's type-badge: violet for a stable release, amber for a pre-release.
export function Channel({ channel }: { channel: string }) {
  const t = useT();
  const known = channel === "stable" || channel === "beta" || channel === "alpha";
  return <span className={`type-badge ${channel === "stable" ? "plugin" : "automation"}`}>{known ? t(`store.channel.${channel}` as MessageKey) : channel}</span>;
}

// The colour of the icon of a plugin, by kind (the design colours each item).
const KIND_COLOR: Record<string, string> = { manager: "#38bdf8", integration: "#10b981", feature: "#a78bfa", other: "#9aa3b5" };

export function CatalogIcon({ plugin: p }: { plugin: StorePlugin }) {
  const color = KIND_COLOR[kindOf(p)];
  return (
    <div className="catalog-icon" aria-hidden="true" style={{ background: `${color}1a`, borderColor: `${color}44`, color }}>
      {(p.name || p.id).slice(0, 1).toUpperCase()}
    </div>
  );
}

export function PluginCard({
  plugin: p,
  plugins: allPlugins,
  canInstall,
  working,
  progress,
  onOpen,
  onOpenRepair,
  onAct,
}: {
  plugin: StorePlugin;
  // Every plugin of the catalog, so an unmet need can name the plugins that offer it.
  plugins: StorePlugin[];
  canInstall: boolean;
  working: Working | null;
  // The step of this plugin's running action, when its bar is drawn in the card.
  progress?: StoreProgress | null;
  onOpen: () => void;
  onOpenRepair: (p: StorePlugin) => void;
  onAct: (p: StorePlugin, action: Action) => void;
}) {
  const t = useT();
  const v = offered(p);
  const busy = working !== null;
  const mine = working?.id === p.id ? working.action : null;
  const blocked = !v ? p.versions.find((x) => !x.compatible && !x.yanked) : undefined;
  const unmet = unmetOf(v);
  const pinned = !!p.installed?.pinned;
  const unusable = unmet.length > 0;
  const { lang } = useLanguage();
  const desc = lang === "it" && p.description_i18n?.it ? p.description_i18n.it : p.description_i18n?.en || p.description;
  return (
    <li className="catalog-card" aria-busy={mine ? true : undefined}>
      {/* The whole card opens the description (#618): one real button, empty and stretched over the card by CSS, so the keyboard and screen readers get a control named after the item, and the i of before is gone. The actions sit above it. */}
      <button type="button" className="catalog-open" onClick={onOpen} aria-label={t("store.card.info", { name: p.name })} />
      <div>
        <div className="catalog-head">
          <div className="catalog-identity">
            <CatalogIcon plugin={p} />
            <div>
              <h3 className="catalog-name">{p.name}</h3>
              <div className="catalog-sub">{v ? `v${v.version} · ${p.source}` : `${t("store.card.noVersion")} · ${p.source}`}</div>
            </div>
          </div>
          {v && <Channel channel={v.channel} />}
        </div>
        {desc && <p className="catalog-desc">{desc}</p>}
      </div>
      <div>
        {blocked && (
          <div className="prereq-block">
            <span className="prereq-label">{t("store.card.requires")}</span>
            <div className="prereq-pills">
              <span className="prereq-pill missing">✕ {blocked.incompatible_reason || t("store.detail.incompatibleNoReason")}</span>
            </div>
          </div>
        )}
        {!blocked && <UnmetNeeds needs={unmet} plugins={allPlugins} />}
        {mine && progress !== undefined && <StepBar progress={progress} label={p.name} />}
        <div className="catalog-footer">
          <span className="catalog-meta-note">
            {p.installed ? t("store.card.installed", { version: p.installed.version }) : t("store.card.notInstalled")}
            {p.installed?.pinned && <> · {t("store.card.pinned")}</>}
            {hasUpdate(p) && v && !p.installed?.pinned && <> · {t("store.card.update", { version: v.version })}</>}
            {p.audience === "admin" && <> · {t("store.card.admin")}</>}
          </span>
          {/* Install, or for an installed plugin Update, Repair and Remove. Each sits above the stretched card button, so it acts without opening the description (#618). */}
          <div className="catalog-actions">
            {!p.installed ? (
              <Button className="install-btn" disabled={!canInstall || !v || busy || unusable} aria-busy={mine === "install"} aria-label={`${t("store.install")}: ${p.name}`} onClick={() => onAct(p, "install")}>
                {mine === "install" ? t("store.installing") : t("store.install")}
              </Button>
            ) : (
              <>
                {hasUpdate(p) && v && !pinned && (
                  <Button className="install-btn" disabled={!canInstall || busy} aria-busy={mine === "update"} aria-label={`${t("store.update")}: ${p.name}`} onClick={() => onAct(p, "update")}>
                    {mine === "update" ? t("store.updating") : t("store.update")}
                  </Button>
                )}
                {/* An installed plugin always offers Remove and Repair, update or not (#573). */}
                <Button className="install-btn" disabled={!canInstall || busy} aria-busy={mine === "repair"} aria-label={`${t("store.repair")}: ${p.name}`} onClick={() => onOpenRepair(p)}>
                  {mine === "repair" ? t("store.repairing") : t("store.repair")}
                </Button>
                <Button className="install-btn danger-ghost" disabled={!canInstall || busy} aria-busy={mine === "remove"} aria-label={`${t("store.remove")}: ${p.name}`} onClick={() => onAct(p, "remove")}>
                  {mine === "remove" ? t("store.removing") : t("store.remove")}
                </Button>
              </>
            )}
          </div>
        </div>
      </div>
    </li>
  );
}
