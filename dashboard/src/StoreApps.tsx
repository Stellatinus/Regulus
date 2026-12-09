import { useEffect, useRef, useState } from "react";
import { ApiError, fetchAgents, fetchApps, installStoreApp, refreshApps, type Agent, type AppsOverview, type StoreApp, type StoreAppVersion } from "./api";
import { APPS_PERMISSION, appsErrorText } from "./apps";
import { useLanguage, useT, type MessageKey } from "./i18n";
import { Button, StatusBadge } from "./components";

// The apps of the Regulus Store (regulus-apps, #774): the hub reads the signed
// apps index and lists what this hub can install; Install asks the hub, which
// downloads the package, checks it against the signed index and has the helper
// start the app. It shows only what the hub returns, and a refusal is never
// shown as a success. Updating and removing an app are on the Apps page.

export { APPS_PERMISSION as STORE_APPS_PERMISSION };

// How long the page waits for the answer of an install: the hub waits ten
// minutes for its helper (an image can be pulled), so this is only the point
// where the page stops saying "installing" for good.
export const APP_ANSWER_DEADLINE_MS = 11 * 60 * 1000;

// The store's own refusals (the package could not be had). Anything else is a
// refusal of the apps (Docker missing, the file refused...).
const STORE_APP_CODES = new Set(["app_not_found", "version_not_offered", "no_compatible_version", "download_failed", "source_unavailable"]);

type T = ReturnType<typeof useT>;

export function storeAppErrorText(t: T, err: unknown): string {
  if (err instanceof ApiError && err.code && STORE_APP_CODES.has(err.code)) return t(`store.error.${err.code}` as MessageKey);
  return appsErrorText(t, err).text;
}

// offeredApp is the version Install installs: the latest that this hub can run.
export function offeredApp(a: StoreApp): StoreAppVersion | undefined {
  return a.versions.find((v) => v.version === a.latest);
}

export function StoreApps({ apps, canInstall, onChanged }: { apps: StoreApp[]; canInstall: boolean; onChanged: () => void }) {
  const t = useT();
  const { lang } = useLanguage();
  const [confirm, setConfirm] = useState<StoreApp | null>(null);
  const [working, setWorking] = useState<StoreApp | null>(null);
  const [notice, setNotice] = useState<{ kind: "done" | "error"; text: string } | null>(null);

  const title = (a: StoreApp) => a.title[lang] || a.title.en || a.id;
  const run = async (a: StoreApp, node: string) => {
    const v = offeredApp(a);
    if (!v) return;
    setWorking(a);
    setNotice(null);
    try {
      await Promise.race([
        installStoreApp(a.id, v.version, node || undefined),
        new Promise<never>((_, reject) => setTimeout(() => reject(new Error("no answer")), APP_ANSWER_DEADLINE_MS)),
      ]);
      setNotice({ kind: "done", text: t("store.apps.done", { name: title(a), version: v.version }) });
      onChanged();
    } catch (err) {
      setNotice({ kind: "error", text: t("store.apps.failed", { message: err instanceof ApiError ? storeAppErrorText(t, err) : t("store.error.noAnswer") }) });
    } finally {
      setWorking(null);
    }
  };

  return (
    <section className="store-apps" aria-label={t("store.apps.title")}>
      <div className="ws-section-head">
        <span className="ws-section-title">{t("store.apps.title")}</span>
      </div>
      <p className="store-note-inline">{t("store.apps.sub")}</p>
      {!canInstall && <p className="store-note">{t("store.apps.noPermission", { permission: APPS_PERMISSION })}</p>}
      {working && (
        <p role="status" aria-busy="true" className="store-note">
          {t("store.apps.working", { name: title(working) })}
        </p>
      )}
      {!working && notice && (
        <p role={notice.kind === "error" ? "alert" : "status"} className={notice.kind === "error" ? "offline-banner" : "store-note"}>
          {notice.text}
        </p>
      )}
      <ul className="catalog-grid">
        {apps.map((a) => {
          const v = offeredApp(a);
          const blocked = !v ? a.versions.find((x) => !x.compatible && !x.yanked) : undefined;
          const cat = `store.apps.category.${a.category}` as MessageKey;
          const catText = t(cat);
          return (
            <li key={a.id} className="catalog-card" aria-busy={working?.id === a.id ? true : undefined}>
              <div>
                <div className="catalog-head">
                  <div className="catalog-identity">
                    <div className="catalog-icon" aria-hidden="true" style={{ background: "#f59e0b1a", borderColor: "#f59e0b44", color: "#f59e0b" }}>
                      {title(a).slice(0, 1).toUpperCase()}
                    </div>
                    <div>
                      <h3 className="catalog-name">{title(a)}</h3>
                      <div className="catalog-sub">{v ? `v${v.version} · ${a.source}` : `${t("store.apps.noVersion")} · ${a.source}`}</div>
                    </div>
                  </div>
                  {v && <span className={`type-badge ${v.channel === "stable" ? "plugin" : "automation"}`}>{t(`store.channel.${v.channel}` as MessageKey)}</span>}
                </div>
                <p className="catalog-desc">{a.description[lang] || a.description.en}</p>
              </div>
              <div>
                {blocked && (
                  <div className="prereq-block">
                    <div className="prereq-pills">
                      <span className="prereq-pill missing">✕ {blocked.incompatible_reason || t("store.detail.incompatibleNoReason")}</span>
                    </div>
                  </div>
                )}
                <div className="catalog-footer">
                  <span className="catalog-meta-note">
                    {a.installed ? t("store.card.installed", { version: a.installed.version }) : t("store.card.notInstalled")}
                    {a.category && <> · {catText === cat ? a.category : catText}</>}
                    {a.suggested && <> · {t("store.apps.suggested")}</>}
                  </span>
                  <div className="catalog-actions">
                    {!a.installed && (
                      <Button
                        className="install-btn"
                        disabled={!canInstall || !v || working !== null}
                        aria-busy={working?.id === a.id}
                        aria-label={`${t("store.install")}: ${title(a)}`}
                        onClick={() => setConfirm(a)}
                      >
                        {working?.id === a.id ? t("store.installing") : t("store.install")}
                      </Button>
                    )}
                  </div>
                </div>
              </div>
            </li>
          );
        })}
      </ul>
      {confirm && (
        <AppConfirm
          app={confirm}
          name={title(confirm)}
          onCancel={() => setConfirm(null)}
          onConfirm={(node) => {
            const a = confirm;
            setConfirm(null);
            void run(a, node);
          }}
        />
      )}
    </section>
  );
}

// A server an app can be installed on: "" is the hub's own machine. why is the
// reason it cannot be chosen, absent when it can.
interface Target {
  id: string;
  node: string;
  label: string;
  hub: boolean;
  why?: MessageKey;
  missing?: string;
}

// targetOf says whether a server can run apps, from what its overview says.
export function targetOf(agent: Agent, o: AppsOverview | null): Target {
  const hub = agent.role === "hub";
  const base = { id: agent.id, node: hub ? "" : agent.id, label: agent.name || agent.hostname || agent.id, hub };
  if (!o) return { ...base, why: "store.apps.target.unknown" };
  if (o.helper !== "ready") return { ...base, why: `store.apps.target.${o.helper}` as MessageKey };
  if (o.runtime.ready) return base;
  const m = o.runtime.missing ?? [];
  if (m.includes("docker")) return { ...base, why: "store.apps.target.docker" };
  if (m.includes("compose")) return { ...base, why: "store.apps.target.compose" };
  if (m.includes("daemon")) return { ...base, why: "store.apps.target.daemon" };
  return { ...base, why: "store.apps.target.docker" };
}

// useTargets reads the servers and, for each, whether Docker is ready there.
function useTargets(): Target[] | null {
  const [targets, setTargets] = useState<Target[] | null>(null);
  useEffect(() => {
    const c = new AbortController();
    (async () => {
      let list: Agent[] = [];
      try {
        const got = await fetchAgents(c.signal);
        list = Array.isArray(got) ? got.filter((a) => !a.update_only) : [];
      } catch {
        // Without the list the hub is the only choice, as before.
      }
      if (!list.some((a) => a.role === "hub")) list = [{ id: "", role: "hub", name: "" } as Agent, ...list];
      const look = async (a: Agent): Promise<Target> => {
        const node = a.role === "hub" ? "" : a.id;
        try {
          let o = await fetchApps(c.signal, node || undefined);
          // Only the root helper can ask the daemon: ask it once.
          if (o.helper === "ready" && o.runtime.installed && o.runtime.compose && !o.runtime.checked) o = await refreshApps(node || undefined);
          return targetOf(a, o);
        } catch {
          return targetOf(a, null);
        }
      };
      const all = await Promise.all(list.map(look));
      if (!c.signal.aborted) setTargets(all);
    })();
    return () => c.abort();
  }, []);
  return targets;
}

// AppConfirm is what Install asks first: what installing pulls, the
// permissions the version asks for and on which server it goes. A server
// without Docker is listed with the reason and cannot be chosen.
function AppConfirm({ app, name, onCancel, onConfirm }: { app: StoreApp; name: string; onCancel: () => void; onConfirm: (node: string) => void }) {
  const t = useT();
  const targets = useTargets();
  const [picked, setPicked] = useState<string | null>(null);
  const chosen = targets?.find((x) => x.id === picked && !x.why) ?? targets?.find((x) => !x.why);
  const ref = useRef<HTMLDialogElement>(null);
  const v = offeredApp(app);
  useEffect(() => {
    const d = ref.current;
    if (d && typeof d.showModal === "function" && !d.open) d.showModal();
    else if (d && !d.open) d.setAttribute("open", "");
  }, []);
  return (
    <dialog ref={ref} className="store-detail" role="alertdialog" aria-labelledby="store-app-title" onClose={onCancel} onCancel={onCancel}>
      <h3 id="store-app-title" className="catalog-name">
        {t("store.apps.confirmTitle", { name, version: v?.version ?? "" })}
      </h3>
      <div className="prereq-block">
        <span className="prereq-label">{t("store.apps.confirmImages")}</span>
        {v && v.images.length > 0 ? (
          <ul className="plain">
            {v.images.map((i) => (
              <li key={i}>
                <StatusBadge variant="tag" as="code">{i}</StatusBadge>
              </li>
            ))}
          </ul>
        ) : (
          <p className="store-note-inline">{t("store.apps.confirmNone")}</p>
        )}
      </div>
      <div className="prereq-block">
        <span className="prereq-label">{t("store.apps.confirmPermissions")}</span>
        {v && v.permissions.length > 0 ? (
          <div className="prereq-pills">
            {v.permissions.map((p) => (
              <StatusBadge key={p} variant="tag">
                {p}
              </StatusBadge>
            ))}
          </div>
        ) : (
          <p className="store-note-inline">{t("store.apps.confirmNone")}</p>
        )}
      </div>
      <div className="prereq-block">
        <span className="prereq-label" id="store-app-target">{t("store.apps.target.label")}</span>
        {!targets && <p role="status" className="store-note-inline">{t("store.apps.target.loading")}</p>}
        {targets && (
          <ul className="plain" role="radiogroup" aria-labelledby="store-app-target">
            {targets.map((x) => (
              <li key={x.id}>
                <label>
                  <input type="radio" name="store-app-target" value={x.id} checked={chosen?.id === x.id} disabled={!!x.why} onChange={() => setPicked(x.id)} />{" "}
                  {x.hub ? t("apps.node.hub", { name: x.label }) : x.label}
                  {x.why && <span className="muted"> — {t(x.why, { name: x.label })}</span>}
                </label>
              </li>
            ))}
          </ul>
        )}
        {targets && !chosen && <p role="alert" className="notice error">{t("store.apps.target.none")}</p>}
      </div>
      <div className="store-detail-actions">
        <Button className="install-btn" onClick={onCancel}>
          {t("store.confirmRemove.no")}
        </Button>
        <Button className="install-btn" disabled={!chosen} onClick={() => chosen && onConfirm(chosen.node)}>
          {t("store.confirmInstall.yes", { name })}
        </Button>
      </div>
    </dialog>
  );
}
