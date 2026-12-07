import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import {
  ApiError,
  apiErrorText,
  can,
  fetchStore,
  fetchStoreProgress,
  installStorePlugin,
  notifyPluginsChanged,
  removeStorePlugin,
  diagnoseStorePlugin,
  repairStorePlugin,
  updateStorePlugin,
  type StoreCatalog,
  type StoreDiagnosis,
  type StoreProgress,
  type StorePlugin,
  type StoreSource,
  type StoreVersion,
} from "./api";
import { formatAgo } from "./format";
import { useT, type MessageKey } from "./i18n";
import { useSession } from "./session";
import { StoreApps, STORE_APPS_PERMISSION } from "./StoreApps";
import { errorMessage } from "./useApiList";

// The permission that installs plugins. The store backend (internal/store in
// Regulus) defines it; this is the one place the dashboard names it.
export const STORE_INSTALL_PERMISSION = "plugins.manage";

// The "Downloaded" switch (#534) is remembered in this browser. Off shows the
// whole catalogue, on only what is downloaded on the hub, which is what is
// installed: the hub's API knows no plugin that is downloaded and not installed.
const DOWNLOADED_KEY = "regulus.store.downloaded";
const DOWNLOADED_CHANGED = "regulus:store-downloaded";

function readDownloaded(): boolean {
  try {
    return window.localStorage.getItem(DOWNLOADED_KEY) === "on";
  } catch {
    return false; // no storage
  }
}

function useDownloaded(): [boolean, (on: boolean) => void] {
  const on = useSyncExternalStore(
    (cb) => {
      window.addEventListener(DOWNLOADED_CHANGED, cb);
      window.addEventListener("storage", cb);
      return () => {
        window.removeEventListener(DOWNLOADED_CHANGED, cb);
        window.removeEventListener("storage", cb);
      };
    },
    readDownloaded,
    () => false,
  );
  const set = useCallback((next: boolean) => {
    try {
      window.localStorage.setItem(DOWNLOADED_KEY, next ? "on" : "off");
    } catch {
      // not saved
    }
    window.dispatchEvent(new Event(DOWNLOADED_CHANGED));
  }, []);
  return [on, set];
}

type State =
  | { kind: "loading" }
  | { kind: "error"; message: string }
  | { kind: "ready"; data: StoreCatalog };

const KINDS = ["manager", "integration", "feature"] as const;
const kindOf = (p: StorePlugin) => (p.kind && (KINDS as readonly string[]).includes(p.kind) ? p.kind : "other");

// The versions a hub may install: they run here and are not yanked.
const installable = (p: StorePlugin) => p.versions.filter((v) => v.compatible && !v.yanked);

// The version offered: the newest the index calls latest if it is installable,
// else the first installable one (the hub lists versions newest first).
export function offered(p: StorePlugin): StoreVersion | undefined {
  const ok = installable(p);
  return ok.find((v) => v.version === p.latest) ?? ok[0];
}

export const hasUpdate = (p: StorePlugin) => {
  const v = offered(p);
  return !!p.installed && !!v && v.version !== p.installed.version;
};

// What a version needs from the hub, as a list (a plain string is a required
// capability).
export const needsOf = (v?: StoreVersion) =>
  (v?.needs ?? []).map((n) => (typeof n === "string" ? { capability: n, optional: false } : { capability: n.capability, optional: !!n.optional }));

// A version that asks for permissions or needs other capabilities is not
// installed from a card without showing them first (#532): the card's Install
// never skips what the description page shows.
export const needsApproval = (v?: StoreVersion) => !!v && ((v.permissions?.length ?? 0) > 0 || needsOf(v).length > 0);

type Action = "install" | "update" | "remove" | "repair";
type Working = { id: string; name: string; action: Action };
type Notice = { kind: "done" | "error"; text: string };

const STORE_CODES = new Set([
  "plugin_not_found",
  "app_not_found",
  "not_installed",
  "source_unknown",
  "already_installed",
  "up_to_date",
  "source_ambiguous",
  "no_source",
  "plugins_off",
  "busy",
  "no_compatible_version",
  "version_not_offered",
  "source_unavailable",
  "download_failed",
  "helper_timeout",
  "plugin_unhealthy",
]);
const HELPER_CODES = new Set([
  "not_verified",
  "checksum",
  "incompatible",
  "yanked",
  "unsafe_package",
  "bad_manifest",
  "already_installed",
  "not_installed",
  "source_mismatch",
  "hand_installed",
  "plugins_dir",
  "test_only",
  "internal",
]);

// storeErrorText is the text of a refused install, update or removal in the
// language of the page. The store's codes have texts of their own ("busy" and
// "plugin_not_found" mean other things elsewhere), so they are not in the hub's
// general list; anything else (a lost session, no permission, the network)
// falls back to the usual text of the error.
export function storeErrorText(t: ReturnType<typeof useT>, err: unknown): string {
  if (err instanceof ApiError && err.code) {
    const text = storeCodeText(t, err.code, String(err.args?.helper_code ?? ""));
    // The supervisor's reason for an unhealthy plugin (its own words, in English).
    const reason = err.code === "plugin_unhealthy" ? String(err.args?.reason ?? "") : "";
    if (text) return reason ? `${text} (${reason})` : text;
  }
  return apiErrorText(t, err);
}

// storeCodeText is the text of a store code (and of the helper's own code), or
// "" when the code is not one of the store's. A failed operation that another
// administrator started (GET /api/store/progress) carries the same codes.
function storeCodeText(t: ReturnType<typeof useT>, code: string, helper: string): string {
  if (code === "helper_failed")
    return HELPER_CODES.has(helper) ? t(`store.error.helper.${helper}` as MessageKey) : t("store.error.helper_failed", { code: helper || "?" });
  return STORE_CODES.has(code) ? t(`store.error.${code}` as MessageKey) : "";
}

// How long the page waits for the answer of an install, update, removal or
// repair: the hub waits two minutes for its helper and a download can take
// longer, so this is only the point where the page stops saying "installing"
// for good (#524).
export const ANSWER_DEADLINE_MS = 5 * 60 * 1000;

class NoAnswer extends Error {}

function withDeadline<T>(p: Promise<T>, ms: number): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => reject(new NoAnswer("no answer")), ms);
    p.then(
      (v) => {
        clearTimeout(timer);
        resolve(v);
      },
      (e: unknown) => {
        clearTimeout(timer);
        reject(e instanceof Error ? e : new Error(String(e)));
      },
    );
  });
}

// How often the page asks the hub where an install, update or removal is: fast
// while one is running (here or started elsewhere), slowly otherwise, so a
// reload, or another administrator's operation, shows up.
export const PROGRESS_POLL_MS = 1000;
export const PROGRESS_IDLE_POLL_MS = 5000;

const STEPS = ["downloading", "verifying", "installing", "removing", "repairing", "testing", "rolling_back"];

// stepText is the text of the current step, in the language of the page.
export function stepText(t: ReturnType<typeof useT>, p: StoreProgress | null): string {
  if (p?.state === "failed")
    return t("store.step.failed", { reason: storeCodeText(t, p.code ?? "", p.helper_code ?? "") || p.message || t("store.step.unknown") });
  if (!p || !p.step || !STEPS.includes(p.step)) return t("store.step.starting");
  if (p.step === "downloading" && p.percent >= 0) return t("store.step.downloadingPercent", { percent: p.percent });
  return t(`store.step.${p.step}` as MessageKey);
}

const sourceClass = { ok: "connected", error: "offline", expired: "stale" } as const;

// StorePage is the Regulus Store: the plugins the hub's sources offer, read
// from GET /api/store. It shows only what the hub returns. Install, update and
// remove ask the hub, which runs them through its root helper; what it answers
// is shown as it is, a refusal never as a success.
export function StorePage() {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const [state, setState] = useState<State>({ kind: "loading" });
  const [query, setQuery] = useState("");
  const [downloaded, setDownloaded] = useDownloaded();
  const [kind, setKind] = useState("all");
  const [open, setOpen] = useState<string | null>(null);
  // The card's Repair opens the description page with the diagnosis already shown (#573).
  const [repairFirst, setRepairFirst] = useState(false);
  // An install, update or removal blocks for up to two minutes. While one runs,
  // every action is off; the state lives here, not in the detail dialog, so
  // closing the dialog does not forget it.
  const [working, setWorking] = useState<Working | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);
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
        const call =
          action === "install"
            ? installStorePlugin(p.id, { version, source: p.source })
            : action === "update"
              ? updateStorePlugin(p.id, version)
              : action === "repair"
                ? repairStorePlugin(p.id)
                : removeStorePlugin(p.id);
        // The hub waits two minutes for its helper and answers; if no answer
        // comes at all the dialog must still end (#524).
        const r = await withDeadline(call, ANSWER_DEADLINE_MS);
        const nothing = action === "repair" && (r.actions ?? []).length === 0;
        setNotice({ kind: "done", text: t((nothing ? "store.done.repairNone" : `store.done.${action}`) as MessageKey, { name: p.name, version: r.version ?? version ?? "" }) });
        // What shows plugins (the node window's tabs) reads them again, and so does the catalog.
        notifyPluginsChanged();
        setReload((n) => n + 1);
      } catch (err) {
        const failed: Record<Action, MessageKey> = { install: "store.installFailed", update: "store.updateFailed", remove: "store.removeFailed", repair: "store.repairFailed" };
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
  const polling = working !== null || remote?.state === "running";
  const wasRunning = useRef(false);
  useEffect(() => {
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
  }, [polling]);
  // An operation that someone else started has ended: read the catalog and the
  // plugin tabs again, as after our own.
  useEffect(() => {
    const running = remote?.state === "running";
    if (wasRunning.current && !running && working === null) {
      notifyPluginsChanged();
      setReload((n) => n + 1);
    }
    wasRunning.current = running;
  }, [remote, working]);

  // A card's button: remove always asks; install and update ask when the
  // version has permissions or needs to show, and go straight on otherwise.
  const act = (p: StorePlugin, action: Action) => {
    const v = offered(p);
    if (action === "remove" || needsApproval(v)) setConfirm({ plugin: p, action });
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

  const plugins = useMemo(() => (state.kind === "ready" ? state.data.plugins : []), [state]);
  const shown = useMemo(() => {
    const q = query.trim().toLowerCase();
    // The Updates view is gone (#534): a plugin with an update stays reachable
    // on its card, and the updatable ones come first.
    return plugins
      .filter(
        (p) =>
          (q === "" || `${p.name} ${p.id} ${p.description ?? ""}`.toLowerCase().includes(q)) &&
          (kind === "all" || kindOf(p) === kind) &&
          (!downloaded || !!p.installed),
      )
      .sort((a, b) => Number(hasUpdate(b)) - Number(hasUpdate(a)));
  }, [plugins, query, downloaded, kind]);
  const updates = useMemo(() => plugins.filter(hasUpdate).length, [plugins]);
  // The apps of the store (#774) follow the search and the Downloaded switch;
  // the kinds are the plugins' own, so choosing one leaves the apps out.
  const apps = useMemo(() => (state.kind === "ready" ? (state.data.apps ?? []) : []), [state]);
  const shownApps = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (kind !== "all") return [];
    return apps.filter(
      (a) => (q === "" || `${a.title.en} ${a.title.it} ${a.id} ${a.description.en} ${a.description.it}`.toLowerCase().includes(q)) && (!downloaded || !!a.installed),
    );
  }, [apps, query, downloaded, kind]);

  // What is busy: our own action, or an operation the hub says is running
  // (started in another tab or by another administrator, or before a reload).
  const running = remote?.state === "running" ? remote : null;
  const current: Working | null =
    working ?? (running ? { id: running.plugin, name: plugins.find((p) => p.id === running.plugin)?.name ?? running.plugin, action: running.action } : null);
  const shownProgress = current ? (running && running.plugin === current.id ? running : null) : remote?.state === "failed" ? remote : null;

  if (state.kind === "loading") return <p role="status">{t("store.loading")}</p>;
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
  const canInstall = can(session?.user, STORE_INSTALL_PERMISSION) && installerState === "ready";
  const detail = plugins.find((p) => p.id === open);

  return (
    <div className="store">
      {!detail && <ActionStatus working={current} notice={notice} progress={shownProgress} bar={!shown.some((p) => p.id === current?.id)} />}
      <SourceList sources={sources} />
      {!can(session?.user, STORE_INSTALL_PERMISSION) && <p className="store-note">{t("store.noPermission", { permission: STORE_INSTALL_PERMISSION })}</p>}
      {can(session?.user, STORE_INSTALL_PERMISSION) && installerState === "helper_missing" && (
        <p role="alert" className="store-note">
          {t("store.helperMissing")}
        </p>
      )}
      {can(session?.user, STORE_INSTALL_PERMISSION) && installerState === "plugins_off" && (
        <p role="alert" className="store-note">
          {t("store.pluginsOff")}
        </p>
      )}
      {sources.length === 0 ? (
        <Empty title={t("store.empty.noSources.title")} body={t("store.empty.noSources.body")} />
      ) : plugins.length === 0 && apps.length === 0 ? (
        <Empty title={t("store.empty.noPlugins.title")} body={t("store.empty.noPlugins.body")} />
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
              <input
                type="search"
                className="search-input"
                aria-label={t("store.search")}
                placeholder={t("store.search")}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
            </div>
            {/* The design's category pills: the kinds, and the Downloaded switch (#534) drawn as one more pill. */}
            <div className="store-cat-pills" role="group" aria-label={t("store.kind.all")}>
              {["all", ...KINDS, "other"].map((k) => (
                <button key={k} type="button" className="filter-chip" aria-pressed={kind === k} onClick={() => setKind(k)}>
                  {t(`store.kind.${k}` as MessageKey)}
                </button>
              ))}
              <button type="button" className="filter-chip" role="switch" aria-checked={downloaded} aria-pressed={undefined} onClick={() => setDownloaded(!downloaded)}>
                {t("store.downloaded")}
                {updates > 0 && <span className="seg-count">{t("store.updatesAvailable", { count: updates })}</span>}
              </button>
            </div>
          </div>
          {shown.length === 0 && shownApps.length === 0 ? (
            <div className="store-empty" role="status">
              <p>{downloaded && query.trim() === "" && kind === "all" ? t("store.empty.nothingDownloaded") : t("store.empty.noMatch")}</p>
            </div>
          ) : (
            <>
              {shown.length > 0 && (
                <ul className="catalog-grid">
                  {shown.map((p) => (
                    <PluginCard
                      key={p.id}
                      plugin={p}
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
              )}
              {shownApps.length > 0 && (
                <StoreApps
                  apps={shownApps}
                  canInstall={can(session?.user, STORE_APPS_PERMISSION)}
                  onChanged={() => setReload((n) => n + 1)}
                />
              )}
            </>
          )}
        </>
      )}
      {confirm && (
        <ActionConfirm
          plugin={confirm.plugin}
          action={confirm.action}
          onCancel={() => setConfirm(null)}
          onConfirm={() => {
            const { plugin, action } = confirm;
            setConfirm(null);
            void run(plugin, action, action === "remove" ? undefined : offered(plugin)?.version);
          }}
        />
      )}
      {detail && (
        <Detail plugin={detail} canInstall={canInstall} working={current} notice={notice} progress={shownProgress} repairFirst={repairFirst} onRun={run} onClose={() => { setOpen(null); setRepairFirst(false); }} />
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

function SourceList({ sources }: { sources: StoreSource[] }) {
  const t = useT();
  if (sources.length === 0) return null;
  return (
    <section className="store-sources" aria-label={t("store.sources")}>
      <div className="ws-section-head">
        <span className="ws-section-title">{t("store.sources")}</span>
      </div>
      <div className="specs-panel">
        {sources.map((s) => (
          <div key={s.name} className="spec-row store-source">
            <span className="spec-key">
              <strong>{s.name}</strong>
              <span className={`type-badge ${s.trust === "official" ? "plugin" : "automation"}`}>{t(`store.source.trust.${s.trust === "official" ? "official" : "custom"}` as MessageKey)}</span>
            </span>
            <span className="spec-val">
              {s.state === "ok" && s.issued_at && <span>{t("store.source.issued", { when: formatAgo(s.issued_at) })}</span>}
              <span className={`status-pill ${sourceClass[s.state] ?? "offline"}`}>{t(`store.source.${s.state}` as MessageKey)}</span>
            </span>
          </div>
        ))}
      </div>
      {sources
        .filter((s) => s.state !== "ok")
        .map((s) => (
          <p key={s.name} role="alert" className="offline-banner">
            {s.error && <>{s.error} </>}
            {t(s.state === "expired" ? "store.source.expiredHint" : "store.source.errorHint")}
          </p>
        ))}
      {sources
        .filter((s) => s.state === "ok" && (s.hidden_by_channel ?? 0) > 0)
        .map((s) => (
          <p key={`hidden-${s.name}`} role="status" className="store-note">
            {t("store.source.hiddenByChannel", { count: s.hidden_by_channel ?? 0, name: s.name, channel: s.channel ?? "stable" })}
          </p>
        ))}
    </section>
  );
}

// ActionStatus says what the running action is, with a progress bar and the
// current step (#530), or how the last one ended. bar is false when the bar is
// drawn elsewhere (inside the card of the plugin that is busy).
function ActionStatus({ working, notice, progress, bar = true }: { working: Working | null; notice: Notice | null; progress: StoreProgress | null; bar?: boolean }) {
  const t = useT();
  if (working)
    return (
      <div>
        <p role="status" aria-busy="true" className="store-note">
          {t(`store.working.${working.action}` as MessageKey, { name: working.name })}
        </p>
        {bar && <StepBar progress={progress} label={working.name} />}
      </div>
    );
  // Another administrator's operation failed and nothing of ours says otherwise.
  if (!notice && progress?.state === "failed")
    return (
      <div role="alert" className="offline-banner">
        <StepBar progress={progress} label={progress.plugin} />
      </div>
    );
  if (!notice) return null;
  return notice.kind === "error" ? (
    <p role="alert" className="offline-banner" style={{ marginBottom: 16 }}>
      {notice.text}
    </p>
  ) : (
    <p role="status" className="store-note">
      {notice.text}
    </p>
  );
}

// StepBar is the progress bar and the text of the step, drawn with the
// design's update-progress-box. The download has a real percentage; the other
// steps, an indeterminate bar with their name. The step is in a polite live
// region, so it is announced as it changes.
function StepBar({ progress, label }: { progress: StoreProgress | null; label: string }) {
  const t = useT();
  const text = stepText(t, progress);
  const failed = progress?.state === "failed";
  const known = !!progress && !failed && progress.percent >= 0;
  return (
    <div className="update-progress-box">
      <div className="update-progress-meta">
        <span aria-live="polite">{text}</span>
        {known && <span className="mono">{progress.percent}%</span>}
      </div>
      <div
        role="progressbar"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={known ? progress.percent : undefined}
        aria-valuetext={text}
        className={`progress-track${failed ? " failed" : known ? "" : " indeterminate"}`}
      >
        <div className="progress-fill mesh" style={failed ? { width: "100%" } : known ? { width: `${progress.percent}%` } : undefined} />
      </div>
    </div>
  );
}

// The design's type-badge: violet for a stable release, amber for a pre-release.
function Channel({ channel }: { channel: string }) {
  const t = useT();
  const known = channel === "stable" || channel === "beta" || channel === "alpha";
  return <span className={`type-badge ${channel === "stable" ? "plugin" : "automation"}`}>{known ? t(`store.channel.${channel}` as MessageKey) : channel}</span>;
}

// The colour of the icon of a plugin, by kind (the design colours each item).
const KIND_COLOR: Record<string, string> = { manager: "#38bdf8", integration: "#10b981", feature: "#a78bfa", other: "#9aa3b5" };

function CatalogIcon({ plugin: p }: { plugin: StorePlugin }) {
  const color = KIND_COLOR[kindOf(p)];
  return (
    <div className="catalog-icon" aria-hidden="true" style={{ background: `${color}1a`, borderColor: `${color}44`, color }}>
      {(p.name || p.id).slice(0, 1).toUpperCase()}
    </div>
  );
}

function PluginCard({
  plugin: p,
  canInstall,
  working,
  progress,
  onOpen,
  onOpenRepair,
  onAct,
}: {
  plugin: StorePlugin;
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
        {p.description && <p className="catalog-desc">{p.description}</p>}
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
        {mine && progress !== undefined && <StepBar progress={progress} label={p.name} />}
        <div className="catalog-footer">
          <span className="catalog-meta-note">
            {p.installed ? t("store.card.installed", { version: p.installed.version }) : t("store.card.notInstalled")}
            {hasUpdate(p) && v && <> · {t("store.card.update", { version: v.version })}</>}
            {p.audience === "admin" && <> · {t("store.card.admin")}</>}
          </span>
          {/* Install, or for an installed plugin Update, Repair and Remove. Each sits above the stretched card button, so it acts without opening the description (#618). */}
          <div className="catalog-actions">
            {!p.installed ? (
              <button type="button" className="install-btn" disabled={!canInstall || !v || busy} aria-busy={mine === "install"} aria-label={`${t("store.install")}: ${p.name}`} onClick={() => onAct(p, "install")}>
                {mine === "install" ? t("store.installing") : t("store.install")}
              </button>
            ) : (
              <>
                {hasUpdate(p) && v && (
                  <button type="button" className="install-btn" disabled={!canInstall || busy} aria-busy={mine === "update"} aria-label={`${t("store.update")}: ${p.name}`} onClick={() => onAct(p, "update")}>
                    {mine === "update" ? t("store.updating") : t("store.update")}
                  </button>
                )}
                {/* An installed plugin always offers Remove and Repair, update or not (#573). */}
                <button type="button" className="install-btn" disabled={!canInstall || busy} aria-busy={mine === "repair"} aria-label={`${t("store.repair")}: ${p.name}`} onClick={() => onOpenRepair(p)}>
                  {mine === "repair" ? t("store.repairing") : t("store.repair")}
                </button>
                <button type="button" className="install-btn danger-ghost" disabled={!canInstall || busy} aria-busy={mine === "remove"} aria-label={`${t("store.remove")}: ${p.name}`} onClick={() => onAct(p, "remove")}>
                  {mine === "remove" ? t("store.removing") : t("store.remove")}
                </button>
              </>
            )}
          </div>
        </div>
      </div>
    </li>
  );
}

// ActionConfirm is what a card's button asks before it acts: the permissions
// and the needs of the version about to be installed, or the removal. It
// shows what the description page shows, so the card is never a way around it.
function ActionConfirm({ plugin: p, action, onCancel, onConfirm }: { plugin: StorePlugin; action: Action; onCancel: () => void; onConfirm: () => void }) {
  const t = useT();
  const ref = useRef<HTMLDialogElement>(null);
  const v = offered(p);
  useEffect(() => {
    const d = ref.current;
    if (d && typeof d.showModal === "function" && !d.open) d.showModal();
    else if (d && !d.open) d.setAttribute("open", "");
  }, []);
  const needs = needsOf(v);
  const remove = action === "remove";
  return (
    <dialog ref={ref} className="store-detail" role="alertdialog" aria-labelledby="store-action-title" onClose={onCancel} onCancel={onCancel}>
      {remove ? (
        <>
          <h3 id="store-action-title" className="catalog-name">
            {t("store.confirmRemove.title", { name: p.name })}
          </h3>
          <p className="catalog-desc">{t("store.confirmRemove.body", { name: p.name })}</p>
        </>
      ) : (
        <>
          <h3 id="store-action-title" className="catalog-name">
            {t(action === "update" ? "store.confirmUpdate.title" : "store.confirmInstall.title", { name: p.name, version: v?.version ?? "" })}
          </h3>
          <PermissionsAndNeeds version={v} needs={needs} />
        </>
      )}
      <div className="store-detail-actions">
        <button type="button" className="install-btn" onClick={onCancel}>
          {t("store.confirmRemove.no")}
        </button>
        <button type="button" className={`install-btn${remove ? " danger-ghost" : ""}`} onClick={onConfirm}>
          {remove ? t("store.confirmRemove.yes", { name: p.name }) : t(action === "update" ? "store.confirmUpdate.yes" : "store.confirmInstall.yes", { name: p.name })}
        </button>
      </div>
    </dialog>
  );
}

// PermissionsAndNeeds is what a version asks for, shown before it is installed:
// the permissions it takes and the capabilities it needs, in the design's
// prerequisite block.
function PermissionsAndNeeds({ version: v, needs }: { version: StoreVersion | undefined; needs: ReturnType<typeof needsOf> }) {
  const t = useT();
  return (
    <>
      <div className="prereq-block">
        <span className="prereq-label">{t("store.detail.permissions")}</span>
        <p className="store-note-inline">{t("store.detail.permissionsNote")}</p>
        {v?.permissions && v.permissions.length > 0 ? (
          <ul className="plain">
            {v.permissions.map((perm) => (
              <li key={perm.id}>
                <code className="pkg-tag">{perm.id}</code> {perm.description}
              </li>
            ))}
          </ul>
        ) : (
          <p className="store-note-inline">{t("store.detail.noPermissions")}</p>
        )}
      </div>
      <div className="prereq-block">
        <span className="prereq-label">{t("store.detail.needs")}</span>
        {needs.length === 0 ? (
          <p className="store-note-inline">{t("store.detail.none")}</p>
        ) : (
          <div className="prereq-pills">
            {needs.map((n) => (
              <span key={n.capability} className="pkg-tag">
                {n.optional ? t("store.detail.needsOptional", { capability: n.capability }) : n.capability}
              </span>
            ))}
          </div>
        )}
      </div>
    </>
  );
}

function Detail({
  plugin: p,
  canInstall,
  working,
  notice,
  progress,
  repairFirst,
  onRun,
  onClose,
}: {
  plugin: StorePlugin;
  canInstall: boolean;
  working: Working | null;
  notice: Notice | null;
  progress: StoreProgress | null;
  repairFirst: boolean;
  onRun: (p: StorePlugin, action: Action, version?: string) => Promise<void>;
  onClose: () => void;
}) {
  const t = useT();
  const ref = useRef<HTMLDialogElement>(null);
  const [confirmRemove, setConfirmRemove] = useState(false);
  // Repair (#573) first says what is wrong, and changes nothing until asked.
  const [repair, setRepair] = useState<{ state: "checking" } | { state: "ready"; diagnosis: StoreDiagnosis } | { state: "error"; message: string } | null>(
    repairFirst ? { state: "checking" } : null,
  );
  const v = offered(p);
  const busy = working !== null;
  useEffect(() => {
    const d = ref.current;
    if (d && typeof d.showModal === "function" && !d.open) d.showModal();
    else if (d && !d.open) d.setAttribute("open", "");
  }, []);

  const diagnose = () =>
    diagnoseStorePlugin(p.id).then(
      (diagnosis) => setRepair({ state: "ready", diagnosis }),
      (err: unknown) => setRepair({ state: "error", message: storeErrorText(t, err) }),
    );
  const startRepair = () => {
    setRepair({ state: "checking" });
    void diagnose();
  };

  useEffect(() => {
    if (repairFirst) void diagnose();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const needs = needsOf(v);
  return (
    <dialog ref={ref} className="store-detail" aria-labelledby="store-detail-title" onClose={onClose} onCancel={onClose}>
      <div className="catalog-head">
        <div className="catalog-identity">
          <CatalogIcon plugin={p} />
          <div>
            <h3 id="store-detail-title" className="catalog-name">
              {p.name}
            </h3>
            <div className="catalog-sub">
              {t("store.card.from", { source: p.source })} · {p.id}
            </div>
          </div>
        </div>
        {v && <Channel channel={v.channel} />}
      </div>
      {p.description && <p className="catalog-desc">{p.description}</p>}
      {p.homepage && (
        <p className="store-note-inline" style={{ marginTop: 8 }}>
          <a href={p.homepage} target="_blank" rel="noreferrer noopener">
            {t("store.detail.homepage")}
          </a>
        </p>
      )}

      <PermissionsAndNeeds version={v} needs={needs} />
      <div className="prereq-block">
        <span className="prereq-label">{t("store.detail.provides")}</span>
        {v?.provides && v.provides.length > 0 ? (
          <div className="prereq-pills">
            {v.provides.map((x) => (
              <span key={x} className="pkg-tag">
                {x}
              </span>
            ))}
          </div>
        ) : (
          <p className="store-note-inline">{t("store.detail.none")}</p>
        )}
      </div>

      <div className="prereq-block">
        <span className="prereq-label">{t("store.detail.versions")}</span>
        <div className="specs-panel">
          {p.versions.map((ver) => (
            <div key={ver.version} className={`spec-row${ver.compatible && !ver.yanked ? "" : " incompatible"}`} aria-disabled={!ver.compatible || ver.yanked}>
              <span className="spec-key">
                <strong className="mono">{ver.version}</strong> <Channel channel={ver.channel} />
              </span>
              <span className="spec-val">
                {ver.yanked && <>{t("store.detail.yanked")}</>}
                {!ver.compatible && (ver.incompatible_reason ? t("store.detail.incompatible", { reason: ver.incompatible_reason }) : t("store.detail.incompatibleNoReason"))}
              </span>
            </div>
          ))}
        </div>
      </div>

      <ActionStatus working={working} notice={notice} progress={progress} />
      {confirmRemove && p.installed && (
        <div role="alertdialog" aria-labelledby="store-remove-title" className="update-card">
          <h4 id="store-remove-title" className="update-title">
            {t("store.confirmRemove.title", { name: p.name })}
          </h4>
          <p className="update-desc">{t("store.confirmRemove.body", { name: p.name })}</p>
          <div className="store-detail-actions">
            <button type="button" className="install-btn" onClick={() => setConfirmRemove(false)} disabled={busy}>
              {t("store.confirmRemove.no")}
            </button>
            <button
              type="button"
              className="install-btn danger-ghost"
              disabled={busy}
              onClick={() => {
                setConfirmRemove(false);
                void onRun(p, "remove");
              }}
            >
              {t("store.confirmRemove.yes", { name: p.name })}
            </button>
          </div>
        </div>
      )}
      {repair && (
        <div role="alertdialog" aria-labelledby="store-repair-title" className="update-card">
          <h4 id="store-repair-title" className="update-title">
            {t("store.confirmRepair.title", { name: p.name })}
          </h4>
          {repair.state === "checking" && (
            <p role="status" className="update-desc">
              {t("store.confirmRepair.checking")}
            </p>
          )}
          {repair.state === "error" && (
            <p role="alert" className="update-desc">
              {t("store.confirmRepair.failed", { name: p.name, message: repair.message })}
            </p>
          )}
          {repair.state === "ready" &&
            (repair.diagnosis.findings.length === 0 ? (
              <p className="update-desc">{t("store.confirmRepair.healthy", { name: p.name })}</p>
            ) : (
              <>
                <p className="update-desc">{t("store.confirmRepair.found")}</p>
                <ul className="plain" style={{ marginTop: 8 }}>
                  {repair.diagnosis.findings.map((f) => (
                    <li key={f.code}>{t(`store.finding.${f.code}` as MessageKey)}</li>
                  ))}
                </ul>
                <p className="update-desc">{t("store.confirmRepair.body")}</p>
              </>
            ))}
          <div className="store-detail-actions">
            <button type="button" className="install-btn" onClick={() => setRepair(null)} disabled={busy}>
              {t("store.confirmRemove.no")}
            </button>
            {repair.state === "ready" && repair.diagnosis.findings.some((f) => f.code !== "hand_installed") && (
              <button
                type="button"
                className="install-btn"
                disabled={busy}
                onClick={() => {
                  setRepair(null);
                  void onRun(p, "repair");
                }}
              >
                {t("store.confirmRepair.yes", { name: p.name })}
              </button>
            )}
          </div>
        </div>
      )}
      <div className="store-detail-actions">
        <button type="button" className="install-btn" onClick={onClose}>
          {t("store.detail.close")}
        </button>
        {p.installed && (
          <button type="button" className="install-btn" disabled={!canInstall || busy} onClick={startRepair}>
            {working?.action === "repair" && working.id === p.id ? t("store.repairing") : t("store.repair")}
          </button>
        )}
        {p.installed && (
          <button type="button" className="install-btn danger-ghost" disabled={!canInstall || busy} onClick={() => setConfirmRemove(true)}>
            {working?.action === "remove" && working.id === p.id ? t("store.removing") : t("store.remove")}
          </button>
        )}
        {p.installed ? (
          hasUpdate(p) && v ? (
            <button type="button" className="install-btn" disabled={!canInstall || busy} aria-busy={busy} onClick={() => void onRun(p, "update", v.version)}>
              {working?.action === "update" && working.id === p.id ? t("store.updating") : t("store.updateTo", { version: v.version })}
            </button>
          ) : null
        ) : (
          <button type="button" className="install-btn" disabled={!canInstall || !v || busy} aria-busy={busy} onClick={() => v && void onRun(p, "install", v.version)}>
            {working?.action === "install" && working.id === p.id ? t("store.installing") : v ? t("store.installVersion", { version: v.version }) : t("store.install")}
          </button>
        )}
      </div>
    </dialog>
  );
}
