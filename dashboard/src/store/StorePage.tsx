import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ApiError, can, fetchStore, fetchStoreProgress, installStoreAutomation, installStorePlugin, notifyPluginsChanged, pinStorePlugin, removeStorePlugin, repairStorePlugin, rollbackStorePlugin, unpinStorePlugin, updateStorePlugin, type StoreActionResult, type StoreProgress, type StorePlugin } from "../api";
import { useT, type MessageKey } from "../i18n";
import { useSession } from "../session";
import { StoreApps, STORE_APPS_PERMISSION, offeredApp } from "../StoreApps";
import { errorMessage } from "../useApiList";
import { Availability, Button, CatalogIcon, Notice, Input, StatusBadge } from "../components";
import { ActionConfirm } from "./ActionConfirm";
import { ActionStatus } from "./ActionStatus";
import { Detail } from "./Detail";
import { PluginCard } from "./PluginCard";
import { SourceList } from "./SourceList";
import { ANSWER_DEADLINE_MS, PROGRESS_IDLE_POLL_MS, PROGRESS_POLL_MS, storeErrorText, withDeadline } from "./errors";
import { Action, ActionNotice, KINDS, NoAnswer, STORE_INSTALL_PERMISSION, State, Working, hasUpdate, installChoices, kindOf, needsApproval, offered, useDownloaded } from "./logic";

// Over 300 lines on purpose: the search, the filters and the running action are one state
// over the same list.

// StorePage is the Regulus Store: the plugins the hub's sources offer, read
// from GET /api/store. It shows only what the hub returns. Install, update and
// remove ask the hub, which runs them through its root helper; what it answers
// is shown as it is, a refusal never as a success.
type StoreSection = "all" | "apps" | "plugins" | "automations";

export function StorePage() {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const [state, setState] = useState<State>({ kind: "loading" });
  const [query, setQuery] = useState("");
  const [downloaded, setDownloaded] = useDownloaded();
  const [section, setSection] = useState<StoreSection>("all");
  const [kind, setKind] = useState("all");
  const [open, setOpen] = useState<string | null>(null);
  // The card's Repair opens the description page with the diagnosis already shown (#573).
  const [repairFirst, setRepairFirst] = useState(false);
  // An install, update or removal blocks for up to two minutes. While one runs,
  // every action is off; the state lives here, not in the detail dialog, so
  // closing the dialog does not forget it.
  const [working, setWorking] = useState<Working | null>(null);
  const [notice, setNotice] = useState<ActionNotice | null>(null);
  const [reload, setReload] = useState(0);
  // What the hub says the running (or last) operation is doing (#530); it is
  // what survives a reload and what another administrator started.
  const [remote, setRemote] = useState<StoreProgress | null>(null);
  // The confirmation a card's Install, Update or Remove asks first (#532).
  const [confirm, setConfirm] = useState<{ plugin: StorePlugin; action: Action } | null>(null);

  const run = useCallback(
    async (p: StorePlugin, action: Action, version?: string) => {
      setWorking({ id: p.id, name: p.name, action });
      setNotice(null);
      setRemote(null);
      try {
        let call: Promise<StoreActionResult>;
        if (action === "install") call = installStorePlugin(p.id, { version, source: p.source });
        else if (action === "update") call = updateStorePlugin(p.id, version);
        else if (action === "repair") call = repairStorePlugin(p.id);
        else if (action === "rollback") call = rollbackStorePlugin(p.id);
        else if (action === "pin") call = pinStorePlugin(p.id);
        else if (action === "unpin") call = unpinStorePlugin(p.id);
        else call = removeStorePlugin(p.id);
        // The hub waits two minutes for its helper and answers; if no answer
        // comes at all the dialog must still end (#524).
        const r = await withDeadline(call, ANSWER_DEADLINE_MS);
        const nothing = action === "repair" && (r.actions ?? []).length === 0;
        setNotice({ kind: "done", text: t((nothing ? "store.done.repairNone" : `store.done.${action}`) as MessageKey, { name: p.name, version: r.version ?? version ?? "" }) });
        // What shows plugins (the node window's tabs) reads them again, and so does the catalog.
        notifyPluginsChanged();
        setReload((n) => n + 1);
      } catch (err) {
        const failed: Record<Action, MessageKey> = {
          install: "store.installFailed",
          update: "store.updateFailed",
          remove: "store.removeFailed",
          repair: "store.repairFailed",
          rollback: "store.rollbackFailed",
          pin: "store.pinFailed",
          unpin: "store.unpinFailed",
        };
        const message = err instanceof NoAnswer ? t("store.error.noAnswer") : storeErrorText(t, err);
        setNotice({ kind: "error", text: t(failed[action], { message }) });
      } finally {
        setWorking(null);
        setRemote(null);
      }
    },
    [t],
  );

  // Ask the hub where the operation is: quickly while one runs, slowly
  // otherwise (a reload, or another administrator's operation, shows up).
  const canPlugins = can(session?.user, STORE_INSTALL_PERMISSION);
  const activeRemote = canPlugins ? remote : null;
  const polling = working !== null || activeRemote?.state === "running";
  const wasRunning = useRef(false);
  useEffect(() => {
    if (!canPlugins) return;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const tick = async () => {
      try {
        const r = await fetchStoreProgress();
        const p = r && typeof r === "object" && r.progress ? r.progress : null;
        if (!stopped) setRemote(p);
      } catch {
        // The page keeps what it knew: a refusal or a lost network is not progress.
      }
      if (!stopped) timer = setTimeout(() => void tick(), polling ? PROGRESS_POLL_MS : PROGRESS_IDLE_POLL_MS);
    };
    void tick();
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [canPlugins, polling]);
  // An operation that someone else started has ended: read the catalog and the
  // plugin tabs again, as after our own.
  useEffect(() => {
    const running = activeRemote?.state === "running";
    if (wasRunning.current && !running && working === null) {
      notifyPluginsChanged();
      setReload((n) => n + 1);
    }
    wasRunning.current = running;
  }, [activeRemote, working]);

  // A card's button: remove always asks; install and update ask when the
  // version has permissions or needs to show, or when install offers both
  // stable and a newer pre-release, and go straight on otherwise.
  const act = (p: StorePlugin, action: Action) => {
    const v = offered(p);
    const choices = action === "install" ? installChoices(p.versions) : [];
    if (action === "remove" || needsApproval(v) || choices.length > 1) setConfirm({ plugin: p, action });
    else void run(p, action, v?.version);
  };

  useEffect(() => {
    const controller = new AbortController();
    fetchStore(controller.signal).then(
      (data) => setState({ kind: "ready", data }),
      (err: unknown) => {
        if (controller.signal.aborted) return;
        if (err instanceof ApiError && err.status === 401) return expired?.();
        setState({ kind: "error", message: errorMessage(err) });
      },
    );
    return () => controller.abort();
  }, [expired, reload]);

  // What the person may not use is not drawn (UX-3): plugins need
  // plugins.manage, apps apps.manage. The hub refuses either way (SEC-10).
  const canApps = can(session?.user, STORE_APPS_PERMISSION);
  const plugins = useMemo(() => (state.kind === "ready" && canPlugins ? state.data.plugins : []), [state, canPlugins]);
  const shown = useMemo(() => {
    const q = query.trim().toLowerCase();
    // The Updates view is gone (#534): a plugin with an update stays reachable
    // on its card, and the updatable ones come first.
    return plugins
      .filter(
        (p) =>
          (q === "" || `${p.name} ${p.id} ${p.description ?? ""} ${p.description_i18n?.it ?? ""}`.toLowerCase().includes(q)) &&
          (kind === "all" || kindOf(p) === kind) &&
          (!downloaded || !!p.installed),
      )
      .sort((a, b) => Number(hasUpdate(b)) - Number(hasUpdate(a)));
  }, [plugins, query, downloaded, kind]);
  // The apps of the store (#774) follow the search and the Downloaded switch;
  // the kinds are the plugins' own, so choosing one leaves the apps out.
  const apps = useMemo(() => (state.kind === "ready" && canApps ? (state.data.apps ?? []) : []), [state, canApps]);
  const updates = useMemo(() => {
    const appUpdates = apps.filter((a) => {
      const v = offeredApp(a);
      if (!v) return false;
      const insts = a.installations ?? (a.installed ? [{ node: "", name: "", hub: true, version: a.installed.version }] : []);
      return insts.some((i) => i.version !== "" && i.version !== v.version);
    }).length;
    return plugins.filter(hasUpdate).length + appUpdates;
  }, [plugins, apps]);
  const shownApps = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (kind !== "all") return [];
    return apps.filter(
      (a) =>
        (q === "" || `${a.title.en} ${a.title.it} ${a.id} ${a.description.en} ${a.description.it}`.toLowerCase().includes(q)) &&
        (!downloaded || !!a.installed || (a.installations?.length ?? 0) > 0),
    );
  }, [apps, query, downloaded, kind]);

  // What is busy: our own action, or an operation the hub says is running
  // (started in another tab or by another administrator, or before a reload).
  const running = activeRemote?.state === "running" ? activeRemote : null;
  const current: Working | null =
    working ?? (running ? { id: running.plugin, name: plugins.find((p) => p.id === running.plugin)?.name ?? running.plugin, action: running.action } : null);
  const shownProgress = current ? (running && running.plugin === current.id ? running : null) : activeRemote?.state === "failed" ? activeRemote : null;

  if (state.kind === "loading") return <Notice kind="success">{t("store.loading")}</Notice>;
  if (state.kind === "error")
    return (
      <p role="alert" className="error">
        {t("store.error", { message: state.message })}
      </p>
    );

  const { sources } = state.data;
  // An install cannot work on a hub without its root helper or without
  // plugins_dir: say so before the administrator tries (#524).
  const installerState = state.data.installer?.state ?? "ready";
  const canInstall = canPlugins && installerState === "ready";
  const detail = plugins.find((p) => p.id === open);

  return (
    <div className="store">
      {!detail && <ActionStatus working={current} notice={notice} progress={shownProgress} bar={!shown.some((p) => p.id === current?.id)} />}
      <SourceList sources={sources} />
      {canPlugins && installerState === "helper_missing" && <Availability state="unavailable" urgent reason={t("store.helperMissing")} />}
      {canPlugins && installerState === "plugins_off" && <Availability state="unavailable" urgent reason={t("store.pluginsOff")} />}
      {sources.length === 0 ? (
        <Empty title={t("store.empty.noSources.title")} body={t("store.empty.noSources.body")} />
      ) : plugins.length === 0 && apps.length === 0 ? (
        <Empty title={t(canPlugins ? "store.empty.noPlugins.title" : "store.empty.noApps.title")} body={t(canPlugins ? "store.empty.noPlugins.body" : "store.empty.noApps.body")} />
      ) : (
        <>
          <div className="store-toolbar">
            <div className="search-box">
              <span className="search-icon" aria-hidden="true">
                <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.8">
                  <circle cx="9" cy="9" r="5.5" />
                  <path strokeLinecap="round" d="M13.5 13.5L17 17" />
                </svg>
              </span>
              <Input
                type="search"
                className="search-input"
                aria-label={t("store.search")}
                placeholder={t("store.search")}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
            </div>
            <div className="store-toolbar-filters">
              <div className="store-cat-pills" role="group" aria-label={t("store.section.filterLabel")}>
                {(
                  [
                    { id: "all", label: t("store.section.all") },
                    ...(canApps ? [{ id: "apps", label: t("store.section.apps") }] : []),
                    ...(canPlugins ? [{ id: "plugins", label: t("store.section.plugins") }] : []),
                    { id: "automations", label: t("store.section.automations") },
                  ] as { id: StoreSection; label: string }[]
                ).map((s) => (
                  <Button key={s.id} className="filter-chip" aria-pressed={section === s.id} onClick={() => setSection(s.id)}>
                    {s.label}
                  </Button>
                ))}
                <Button className="filter-chip" role="switch" aria-checked={downloaded} aria-pressed={undefined} onClick={() => setDownloaded(!downloaded)}>
                  {t("store.downloaded")}
                  {updates > 0 && <span className="seg-count">{t("store.updatesAvailable", { count: updates })}</span>}
                </Button>
              </div>
              {canPlugins && (section === "all" || section === "plugins") && (
                <div className="store-cat-pills" role="group" aria-label={t("store.kind.all")}>
                  {["all", ...KINDS, "other"].map((k) => (
                    <Button key={k} className="filter-chip" aria-pressed={kind === k} onClick={() => setKind(k)}>
                      {t(`store.kind.${k}` as MessageKey)}
                    </Button>
                  ))}
                </div>
              )}
            </div>
          </div>
          {(() => {
            const showApps = shownApps.length > 0 && (section === "all" || section === "apps");
            const showPlugins = shown.length > 0 && (section === "all" || section === "plugins");
            const showAutomations =
              section === "automations" ||
              (section === "all" && !downloaded && query.trim() === "" && kind === "all");
            if (!showApps && !showPlugins && !showAutomations) {
              return (
                <div className="store-empty" role="status">
                  <p>{downloaded && query.trim() === "" && kind === "all" ? t("store.empty.nothingDownloaded") : t("store.empty.noMatch")}</p>
                </div>
              );
            }
            const countLabel = (n: number) => (n === 1 ? t("store.section.countOne") : t("store.section.countMany", { count: n }));
            return (
              <>
                {showApps && (
                  <section className="store-section-block" aria-labelledby="store-sec-apps">
                    <div className="store-section-head">
                      <h2 id="store-sec-apps" className="store-section-title">
                        <span className="store-section-dot apps" aria-hidden="true" />
                        <span>{t("store.section.appsTitle")}</span>
                      </h2>
                      <span className="store-section-count">{countLabel(shownApps.length)}</span>
                    </div>
                    <StoreApps
                      apps={shownApps}
                      appNodes={state.data.app_nodes}
                      canInstall={canApps}
                      hideHeader
                      onChanged={() => setReload((n) => n + 1)}
                    />
                  </section>
                )}
                {showPlugins && (
                  <section className="store-section-block" aria-labelledby="store-sec-plugins">
                    <div className="store-section-head">
                      <h2 id="store-sec-plugins" className="store-section-title">
                        <span className="store-section-dot plugins" aria-hidden="true" />
                        <span>{t("store.section.pluginsTitle")}</span>
                      </h2>
                      <span className="store-section-count">{countLabel(shown.length)}</span>
                    </div>
                    <ul className="catalog-grid">
                      {shown.map((p) => (
                        <PluginCard
                          key={p.id}
                          plugin={p}
                          plugins={plugins}
                          canInstall={canInstall}
                          working={current}
                          progress={!detail && current?.id === p.id ? shownProgress : undefined}
                          onOpen={() => setOpen(p.id)}
                          onOpenRepair={() => {
                            setRepairFirst(true);
                            setOpen(p.id);
                          }}
                          onAct={act}
                        />
                      ))}
                    </ul>
                  </section>
                )}
                {showAutomations && (() => {
                  const q = query.trim().toLowerCase();
                  const canAuto = can(session?.user, "automations.manage");
                  const autos = (state.data.automations ?? []).filter((a) => {
                    if (downloaded && !a.installed) return false;
                    if (!q) return true;
                    return `${a.name} ${a.id} ${a.description}`.toLowerCase().includes(q);
                  });
                  return (
                    <section className="store-section-block" aria-labelledby="store-sec-automations">
                      <div className="store-section-head">
                        <h2 id="store-sec-automations" className="store-section-title">
                          <span className="store-section-dot automations" aria-hidden="true" />
                          <span>{t("store.section.automationsTitle")}</span>
                        </h2>
                        <span className="store-section-count">{countLabel(autos.length)}</span>
                      </div>
                      {autos.length === 0 ? (
                        <div className="store-empty">
                          <h3>{t("store.automations.emptyTitle")}</h3>
                          <p>{t("store.automations.emptyBody")}</p>
                          <p>
                            <a href="#/automations">{t("store.automations.designerLink")}</a>
                          </p>
                        </div>
                      ) : (
                        <ul className="catalog-grid">
                          {autos.map((a) => (
                            <li key={a.id} className="catalog-card">
                              <div>
                                <div className="catalog-head">
                                  <div className="catalog-identity">
                                    <CatalogIcon name={a.name || a.id} color="var(--accent-mesh)" />
                                    <div>
                                      <h3 className="catalog-name">{a.name}</h3>
                                      <div className="catalog-sub">{a.latest ? `v${a.latest} · ${a.source}` : a.source}</div>
                                    </div>
                                  </div>
                                  {a.channel && <StatusBadge variant="soft">{a.channel}</StatusBadge>}
                                </div>
                                {a.description && <p className="catalog-desc">{a.description}</p>}
                              </div>
                              <div className="catalog-footer">
                                <span className="catalog-meta-note">
                                  {a.installed ? t("store.card.installed", { version: a.installed.version }) : t("store.card.notInstalled")}
                                </span>
                                <div className="catalog-actions">
                                  {!a.installed && (
                                    <Button
                                      className="install-btn"
                                      disabled={!canAuto}
                                      onClick={() => {
                                        void installStoreAutomation(a.id).then(
                                          () => {
                                            setNotice({ kind: "done", text: t("store.done.install", { name: a.name, version: a.latest ?? "" }) });
                                            setReload((n) => n + 1);
                                          },
                                          (err) => setNotice({ kind: "error", text: storeErrorText(t, err) }),
                                        );
                                      }}
                                    >
                                      {t("store.install")}
                                    </Button>
                                  )}
                                </div>
                              </div>
                            </li>
                          ))}
                        </ul>
                      )}
                    </section>
                  );
                })()}
              </>
            );
          })()}
        </>
      )}
      {confirm && (
        <ActionConfirm
          plugin={confirm.plugin}
          action={confirm.action}
          onCancel={() => setConfirm(null)}
          onConfirm={(version) => {
            const { plugin, action } = confirm;
            setConfirm(null);
            void run(plugin, action, action === "remove" ? undefined : (version ?? offered(plugin)?.version));
          }}
        />
      )}
      {detail && (
        <Detail plugin={detail} plugins={plugins} canInstall={canInstall} working={current} notice={notice} progress={shownProgress} repairFirst={repairFirst} onRun={run} onClose={() => { setOpen(null); setRepairFirst(false); }} />
      )}
    </div>
  );
}

function Empty({ title, body }: { title: string; body: string }) {
  return (
    <div className="store-empty">
      <h3>{title}</h3>
      <p>{body}</p>
    </div>
  );
}
