import { useEffect, useState } from "react";
import { ApiError, fetchAgents, fetchApps, installStoreApp, refreshApps, updateStoreApp, type Agent, type AppsOverview, type StoreApp, type StoreAppInstallation, type StoreAppVersion } from "./api";
import { APPS_PERMISSION, appsErrorText } from "./apps";
import { NAME_RE } from "./AppsShared";
import { useLanguage, useT, type MessageKey } from "./i18n";
import { Button, Dialog, Field, Hint, Input, Radio, StatusBadge, Text, CatalogIcon, Notice } from "./components";
import { installChoices } from "./store/logic";

// Over 300 lines on purpose: the app cards and the dialogs that install and update them
// share the choice of server and the refusal texts.

// The apps of the Regulus Store (regulus-apps, #774): the hub reads the signed
// apps index and lists what this hub can install; Install and Update ask the hub,
// which downloads the package, checks it against the signed index and has the
// helper run it. It shows only what the hub returns, and a refusal is never
// shown as a success.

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

export function installationsOf(a: StoreApp): StoreAppInstallation[] {
  if (a.installations && a.installations.length > 0) return a.installations;
  if (a.installed) return [{ node: "", name: "", hub: true, version: a.installed.version }];
  return [];
}

export function StoreApps({ apps, appNodes, canInstall, hideHeader, onChanged }: { apps: StoreApp[]; appNodes?: { ready: number; unknown: string[] }; canInstall: boolean; hideHeader?: boolean; onChanged: () => void }) {
  const t = useT();
  const { lang } = useLanguage();
  const [confirm, setConfirm] = useState<StoreApp | null>(null);
  const [instanceCollision, setInstanceCollision] = useState<{ appId: string; node: string; message: string } | null>(null);
  const [updatingApp, setUpdatingApp] = useState<StoreApp | null>(null);
  const [working, setWorking] = useState<{ app: StoreApp; kind: "install" | "update" } | null>(null);
  const [notice, setNotice] = useState<{ kind: "done" | "error"; text: string } | null>(null);

  const title = (a: StoreApp) => a.title[lang] || a.title.en || a.id;
  const serverLabel = (inst: StoreAppInstallation) => inst.name || (inst.hub ? t("store.apps.hubLabel") : inst.node);

  const run = async (a: StoreApp, node: string, instance?: string, version?: string) => {
    const v = (version ? a.versions.find((x) => x.version === version) : undefined) ?? offeredApp(a);
    if (!v) return;
    setWorking({ app: a, kind: "install" });
    setNotice(null);
    try {
      await Promise.race([
        installStoreApp(a.id, v.version, node || undefined, instance || undefined),
        new Promise<never>((_, reject) => setTimeout(() => reject(new Error("no answer")), APP_ANSWER_DEADLINE_MS)),
      ]);
      setInstanceCollision(null);
      setNotice({ kind: "done", text: t("store.apps.done", { name: title(a), version: v.version }) });
      onChanged();
    } catch (err) {
      if (err instanceof ApiError && (err.code === "already_installed" || err.args?.helper_code === "apps_already_installed")) {
        setInstanceCollision({ appId: a.id, node, message: storeAppErrorText(t, err) });
        setConfirm(a);
        return;
      }
      setNotice({ kind: "error", text: t("store.apps.failed", { message: err instanceof ApiError ? storeAppErrorText(t, err) : t("store.error.noAnswer") }) });
    } finally {
      setWorking(null);
    }
  };

  const runUpdate = async (a: StoreApp, node: string) => {
    const v = offeredApp(a);
    if (!v) return;
    setWorking({ app: a, kind: "update" });
    setNotice(null);
    try {
      await Promise.race([
        updateStoreApp(a.id, { version: v.version, node: node || undefined }),
        new Promise<never>((_, reject) => setTimeout(() => reject(new Error("no answer")), APP_ANSWER_DEADLINE_MS)),
      ]);
      setNotice({ kind: "done", text: t("store.apps.updateDone", { name: title(a), version: v.version }) });
      onChanged();
    } catch (err) {
      setNotice({ kind: "error", text: t("store.apps.updateFailed", { message: err instanceof ApiError ? storeAppErrorText(t, err) : t("store.error.noAnswer") }) });
    } finally {
      setWorking(null);
    }
  };

  return (
    <section className="store-apps" aria-label={t("store.apps.title")}>
      {!hideHeader && (
        <div className="ws-section-head">
          <span className="ws-section-title">{t("store.apps.title")}</span>
        </div>
      )}
      <Hint variant="fine">{t("store.apps.sub")}</Hint>
      {!canInstall && <Hint variant="section">{t("store.apps.noPermission", { permission: APPS_PERMISSION })}</Hint>}
      {working && (
        <Hint variant="section" role="status" busy>
          {t(working.kind === "update" ? "store.apps.updateWorking" : "store.apps.working", { name: title(working.app) })}
        </Hint>
      )}
      {!working && notice && (
        notice.kind === "error" ? (
          <p role="alert" className="offline-banner">
            {notice.text}
          </p>
        ) : (
          <Hint variant="section" role="status">
            {notice.text}
          </Hint>
        )
      )}
      <ul className="catalog-grid">
        {apps.map((a) => {
          const v = offeredApp(a);
          const badge = v ?? a.versions[0];
          const blocked = !v ? a.versions.find((x) => !x.compatible && !x.yanked) : undefined;
          const cat = `store.apps.category.${a.category}` as MessageKey;
          const catText = t(cat);
          const insts = installationsOf(a);
          const allInstalled = appNodes ? appNodes.ready > 0 && appNodes.unknown.length === 0 && insts.length >= appNodes.ready : insts.length > 0;
          const outdated = v ? insts.filter((i) => i.version !== "" && i.version !== v.version) : [];
          const statusText =
            insts.length === 0
              ? t("store.card.notInstalled")
              : insts.length === 1
                ? t("store.card.installedOn", { version: insts[0].version, server: serverLabel(insts[0]) })
                : t("store.card.installedCount", { count: insts.length, summary: insts.map((i) => `${serverLabel(i)} (${i.version})`).join(", ") });
          const busyHere = working?.app.id === a.id;
          return (
            <li key={a.id} className="catalog-card" aria-busy={busyHere ? true : undefined}>
              <div>
                <div className="catalog-head">
                  <div className="catalog-identity">
                    <CatalogIcon name={title(a)} color="#f59e0b" />
                    <div>
                      <h3 className="catalog-name">{title(a)}</h3>
                      <div className="catalog-sub">{v ? `v${v.version} · ${a.source}` : `${t("store.apps.noVersion")} · ${a.source}`}</div>
                    </div>
                  </div>
                  {badge && <span className={`type-badge ${badge.channel === "stable" ? "plugin" : "automation"}`}>{t(`store.channel.${badge.channel}` as MessageKey)}</span>}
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
                    {statusText}
                    {a.category && <> · {catText === cat ? a.category : catText}</>}
                    {a.suggested && <> · {t("store.apps.suggested")}</>}
                  </span>
                  <div className="catalog-actions">
                    {outdated.length > 0 && v && (
                      <Button
                        className="install-btn"
                        disabled={!canInstall || working !== null}
                        aria-busy={busyHere && working.kind === "update"}
                        aria-label={`${t("store.update")}: ${title(a)}`}
                        onClick={() => setUpdatingApp(a)}
                      >
                        {busyHere && working.kind === "update" ? t("store.updating") : t("store.update")}
                      </Button>
                    )}
                    {!allInstalled && (
                      <Button
                        className="install-btn"
                        disabled={!canInstall || !v || working !== null}
                        aria-busy={busyHere && working.kind === "install"}
                        aria-label={`${t("store.install")}: ${title(a)}`}
                        onClick={() => setConfirm(a)}
                      >
                        {busyHere && working.kind === "install" ? t("store.installing") : t("store.install")}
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
          collision={instanceCollision?.appId === confirm.id ? instanceCollision : null}
          onCancel={() => {
            setConfirm(null);
            setInstanceCollision(null);
          }}
          onConfirm={(node, instance, version) => {
            const a = confirm;
            setConfirm(null);
            void run(a, node, instance, version);
          }}
        />
      )}
      {updatingApp && (
        <AppUpdateConfirm
          app={updatingApp}
          name={title(updatingApp)}
          serverLabel={serverLabel}
          onCancel={() => setUpdatingApp(null)}
          onConfirm={(node) => {
            const a = updatingApp;
            setUpdatingApp(null);
            void runUpdate(a, node);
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
  installedVersion?: string;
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
// without Docker or already running the app is listed with the reason and cannot be chosen.
function AppConfirm({
  app,
  name,
  collision,
  onCancel,
  onConfirm,
}: {
  app: StoreApp;
  name: string;
  collision: { node: string; message: string } | null;
  onCancel: () => void;
  onConfirm: (node: string, instance?: string, version?: string) => void;
}) {
  const t = useT();
  const rawTargets = useTargets();
  const installedMap = new Map(installationsOf(app).map((i) => [i.hub ? "" : i.node, i.version]));
  const targets =
    rawTargets?.map((x) => {
      const installedVersion = installedMap.get(x.node);
      if (installedVersion === undefined) return x;
      return { ...x, why: "store.apps.target.installed" as MessageKey, installedVersion };
    }) ?? null;
  const [picked, setPicked] = useState<string | null>(collision ? (collision.node || "hub") : null);
  const [instance, setInstance] = useState(collision ? `${app.id}-2` : "");
  const choices = installChoices(app.versions);
  const [pickedVersion, setPickedVersion] = useState<string>(() => choices[0]?.version ?? "");
  const needsInstance = collision !== null;
  // A second instance goes to the server that refused the first name, never to another.
  const chosen = collision
    ? targets?.find((x) => x.id === (collision.node || "hub") && (!x.why || x.why === "store.apps.target.installed"))
    : (targets?.find((x) => x.id === picked && !x.why) ?? targets?.find((x) => !x.why));
  const instanceOK = !needsInstance || (NAME_RE.test(instance) && instance !== app.id);
  const v = choices.length > 1 ? (choices.find((c) => c.version === pickedVersion) ?? choices[0]) : offeredApp(app);
  return (
    <Dialog
      title={t("store.apps.confirmTitle", { name, version: v?.version ?? "" })}
      className="store-detail"
      role="alertdialog"
      onClose={onCancel}
      cancelLabel={t("store.confirmRemove.no")}
      submitLabel={t("store.confirmInstall.yes", { name })}
      submitDisabled={!chosen || !instanceOK}
      onConfirm={() => chosen && onConfirm(chosen.node, needsInstance ? instance : undefined, v?.version)}
    >
      {collision && (
        <Notice kind="error" box role="alert">
          <p>{collision.message}</p>
        </Notice>
      )}
      {choices.length > 1 && (
        <div className="prereq-block">
          <span className="prereq-label" id="store-app-version-choice">{t("store.install.chooseVersion")}</span>
          <ul className="plain" role="radiogroup" aria-labelledby="store-app-version-choice">
            {choices.map((c) => (
              <li key={c.version}>
                <Radio
                  name="store-app-version-choice"
                  value={c.version}
                  checked={v?.version === c.version}
                  onChange={() => setPickedVersion(c.version)}
                  label={t("store.install.versionOption", { version: c.version, channel: t(`store.channel.${c.channel}` as MessageKey) })}
                />
              </li>
            ))}
          </ul>
        </div>
      )}
      {needsInstance && (
        <div className="prereq-block">
          <Field label={t("store.apps.instanceLabel")}>
            <Input
              value={instance}
              onChange={(e) => setInstance(e.target.value)}
              spellCheck={false}
              autoComplete="off"
              aria-describedby="store-app-instance-hint"
            />
          </Field>
          <Hint id="store-app-instance-hint" variant="fine">
            {t("store.apps.instanceHint", { example: `${app.id}-kids` })}
          </Hint>
        </div>
      )}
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
          <Hint variant="fine">{t("store.apps.confirmNone")}</Hint>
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
          <Hint variant="fine">{t("store.apps.confirmNone")}</Hint>
        )}
      </div>
      <div className="prereq-block">
        <span className="prereq-label" id="store-app-target">{t("store.apps.target.label")}</span>
        {!targets && <Hint variant="fine" role="status">{t("store.apps.target.loading")}</Hint>}
        {targets && (
          <ul className="plain" role="radiogroup" aria-labelledby="store-app-target">
            {targets.map((x) => (
              <li key={x.id}>
                <Radio name="store-app-target" value={x.id} checked={chosen?.id === x.id} disabled={!!x.why} onChange={() => setPicked(x.id)}
                  label={<>{x.hub ? t("apps.node.hub", { name: x.label }) : x.label}
                                    {x.why && <Text tone="muted"> — {t(x.why, { name: x.label, version: x.installedVersion ?? "" })}</Text>}</>}
                />
              </li>
            ))}
          </ul>
        )}
        {targets && !chosen && <Notice kind="error" box as="p" role="alert">{t("store.apps.target.none")}</Notice>}
      </div>
    </Dialog>
  );
}

function AppUpdateConfirm({
  app,
  name,
  serverLabel,
  onCancel,
  onConfirm,
}: {
  app: StoreApp;
  name: string;
  serverLabel: (inst: StoreAppInstallation) => string;
  onCancel: () => void;
  onConfirm: (node: string) => void;
}) {
  const t = useT();
  const v = offeredApp(app);
  const outdated = v ? installationsOf(app).filter((i) => i.version !== "" && i.version !== v.version) : [];
  const keyOf = (i: StoreAppInstallation) => (i.hub ? "" : i.node);
  const [picked, setPicked] = useState<string | null>(null);
  const chosen = outdated.find((i) => keyOf(i) === picked) ?? outdated[0];
  if (!v || !chosen) return null;
  return (
    <Dialog
      title={t("store.apps.updateTitle", { name, version: v.version })}
      className="store-detail"
      role="alertdialog"
      onClose={onCancel}
      cancelLabel={t("store.confirmRemove.no")}
      submitLabel={t("store.apps.updateYes", { name })}
      onConfirm={() => onConfirm(keyOf(chosen))}
    >
      <Hint>{t("apps.update.dialogBody", { name, from: chosen.version, to: v.version })}</Hint>
      <div className="prereq-block">
        <span className="prereq-label">{t("store.apps.confirmImages")}</span>
        {v.images.length > 0 ? (
          <ul className="plain">
            {v.images.map((i) => (
              <li key={i}>
                <StatusBadge variant="tag" as="code">{i}</StatusBadge>
              </li>
            ))}
          </ul>
        ) : (
          <Hint variant="fine">{t("store.apps.confirmNone")}</Hint>
        )}
      </div>
      <div className="prereq-block">
        <span className="prereq-label">{t("store.apps.confirmPermissions")}</span>
        {v.permissions.length > 0 ? (
          <div className="prereq-pills">
            {v.permissions.map((p) => (
              <StatusBadge key={p} variant="tag">
                {p}
              </StatusBadge>
            ))}
          </div>
        ) : (
          <Hint variant="fine">{t("store.apps.confirmNone")}</Hint>
        )}
      </div>
      {outdated.length > 1 && (
        <div className="prereq-block">
          <span className="prereq-label" id="store-app-update-target">{t("store.apps.updateTargetLabel")}</span>
          <ul className="plain" role="radiogroup" aria-labelledby="store-app-update-target">
            {outdated.map((inst) => {
              const id = keyOf(inst);
              return (
                <li key={id || "hub"}>
                  <Radio
                    name="store-app-update-target"
                    value={id}
                    checked={keyOf(chosen) === id}
                    onChange={() => setPicked(id)}
                    label={`${serverLabel(inst)} (${inst.version})`}
                  />
                </li>
              );
            })}
          </ul>
        </div>
      )}
    </Dialog>
  );
}
