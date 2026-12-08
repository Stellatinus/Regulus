import { useCallback, useEffect, useRef, useState } from "react";
import {
  can,
  checkCustomApp,
  controlApp,
  fetchAgents,
  fetchApps,
  installAppsRuntime,
  installCustomApp,
  refreshApps,
  removeApp,
  type Agent,
  type AppsApp,
  type AppsCheck,
  type AppsOverview,
  type AppsRuntime,
} from "./api";
import { useT, type MessageKey } from "./i18n";
import { useSession } from "./session";
import { Modal } from "./components";
import { AutomatedAppBuilder } from "./AutomatedApp";
import { forgetAutomatedMeta, loadAutomatedMeta, type AutomatedMeta } from "./automatedApps";
import { StoreRequestDialog } from "./StoreRequest";
import { APPS_ANSWER_DEADLINE_MS, appsErrorText, CheckResult, findingText, NAME_RE, NoAnswer, portText, withDeadline } from "./AppsShared";

// The Apps panel of the Services page (#740): the container runtime (Docker),
// the installed apps with Start, Stop, Restart and Remove, and a custom app
// from the administrator's own Compose file. The hub does the work through a
// root helper; this page only asks, and shows what the hub says (docs/apps.md).

export const APPS_PERMISSION = "apps.manage";

// Re-exported: the texts of a refusal and of a finding live in AppsShared.
export { APPS_ANSWER_DEADLINE_MS, appsErrorText, findingText };

type State = { kind: "loading" } | { kind: "error"; message: string } | { kind: "ready"; data: AppsOverview };

export function AppsPanel() {
  const t = useT();
  const session = useSession();
  const allowed = can(session?.user, APPS_PERMISSION);
  const [state, setState] = useState<State>({ kind: "loading" });
  const [busy, setBusy] = useState<string | null>(null); // what is being done, for the message
  const [notice, setNotice] = useState<{ kind: "done" | "error"; text: string; output?: string } | null>(null);
  const [confirmRuntime, setConfirmRuntime] = useState(false);
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<AppsApp | null>(null);
  // The builder of an automated app takes the place of the panel (#812); the Store
  // request is a dialog over the list (#813).
  const [building, setBuilding] = useState(false);
  const [requesting, setRequesting] = useState<AutomatedMeta | null>(null);
  // The server the page is about: "" is the hub's own machine.
  const [node, setNode] = useState("");
  const [servers, setServers] = useState<Agent[]>([]);
  const looked = useRef(false);

  const apply = useCallback((data: AppsOverview) => setState({ kind: "ready", data }), []);

  const load = useCallback(async () => {
    try {
      apply(await fetchApps(undefined, node));
    } catch (err) {
      setState({ kind: "error", message: appsErrorText(t, err).text });
    }
  }, [apply, t, node]);

  useEffect(() => {
    if (!allowed) return;
    const c = new AbortController();
    fetchApps(c.signal, node).then(apply, (err: unknown) => {
      if (!c.signal.aborted) setState({ kind: "error", message: appsErrorText(t, err).text });
    });
    return () => c.abort();
  }, [allowed, apply, t, node]);

  // The servers that can be chosen: the connected ones.
  useEffect(() => {
    if (!allowed) return;
    const c = new AbortController();
    fetchAgents(c.signal).then(
      (list) => setServers(Array.isArray(list) ? list.filter((a) => !a.update_only) : []),
      () => undefined,
    );
    return () => c.abort();
  }, [allowed]);

  const chooseNode = (id: string) => {
    looked.current = false;
    setNotice(null);
    setState({ kind: "loading" });
    setNode(id);
  };

  // The hub sees the docker program itself but only the root helper can ask the
  // daemon, so the first time the page opens with the helper ready it asks.
  const data = state.kind === "ready" ? state.data : null;
  const needsLook = !!data && data.helper === "ready" && data.runtime.installed && data.runtime.compose && !data.runtime.checked;
  const refresh = useCallback(async () => {
    setBusy("refresh");
    setNotice(null);
    try {
      apply(await refreshApps(node));
    } catch (err) {
      const e = appsErrorText(t, err);
      setNotice({ kind: "error", text: e.text, output: e.output });
    } finally {
      setBusy(null);
    }
  }, [apply, t, node]);
  useEffect(() => {
    if (needsLook && !looked.current) {
      looked.current = true;
      void refresh();
    }
  }, [needsLook, refresh]);

  // One change at a time: show that it works, then what it did.
  const run = async (what: string, job: () => Promise<unknown>, done: string) => {
    setBusy(what);
    setNotice(null);
    try {
      await withDeadline(job(), APPS_ANSWER_DEADLINE_MS);
      setNotice({ kind: "done", text: done });
    } catch (err) {
      if (err instanceof NoAnswer) setNotice({ kind: "error", text: t("apps.noAnswer") });
      else {
        const e = appsErrorText(t, err);
        setNotice({ kind: "error", text: e.text, output: e.output });
      }
    }
    try {
      apply(await fetchApps(undefined, node));
    } catch {
      // the notice already says what happened; the list stays as it was
    }
    setBusy(null);
  };

  if (!allowed) return null;
  if (building) {
    return (
      <AutomatedAppBuilder
        node={node}
        servers={servers}
        onClose={() => setBuilding(false)}
        onInstalled={(meta) => {
          setBuilding(false);
          if (meta.node !== node) chooseNode(meta.node);
          setNotice({ kind: "done", text: t("apps.automated.done", { name: meta.id }) });
          void load();
        }}
      />
    );
  }
  const working = busy !== null;
  const rt = data?.runtime;
  return (
    <section className="panel apps-panel" aria-labelledby="apps-heading">
      <div className="section-header">
        <div>
          <h3 id="apps-heading">{t("apps.title")}</h3>
          <p className="muted">{t("apps.subtitle")}</p>
        </div>
      </div>
      {servers.length > 1 && (
        <label className="apps-node">
          {t("apps.node.label")}{" "}
          <select value={node} onChange={(e) => chooseNode(e.target.value)} disabled={working}>
            {servers.map((s) => {
              const isHub = s.role === "hub";
              const label = s.name || s.hostname || s.id;
              return (
                <option key={s.id} value={isHub ? "" : s.id}>
                  {isHub ? t("apps.node.hub", { name: label }) : label}
                </option>
              );
            })}
          </select>
        </label>
      )}
      {state.kind === "loading" && <p role="status">{t("apps.loading")}</p>}
      {state.kind === "error" && <p role="alert" className="notice error">{t("apps.loadError", { message: state.message })}</p>}
      {data && (
        <>
          {data.helper === "helper_missing" && <p role="alert" className="notice error">{t(node ? "apps.helperMissingNode" : "apps.helperMissing")}</p>}
          {data.helper === "node_offline" && <p role="alert" className="notice error">{t("apps.error.node_offline")}</p>}
          {data.helper === "agent_too_old" && <p role="alert" className="notice error">{t("apps.error.agent_too_old")}</p>}
          {rt && (
            <RuntimeCard
              rt={rt}
              disabled={working || data.helper !== "ready"}
              busy={busy}
              onInstall={() => setConfirmRuntime(true)}
              onRefresh={() => void refresh()}
            />
          )}
          {working && busy !== "refresh" && <p role="status" aria-busy="true" className="muted">{t("apps.working")}</p>}
          {notice && (
            <div role={notice.kind === "error" ? "alert" : "status"} className={notice.kind === "error" ? "notice error" : "notice"}>
              <p>{notice.text}</p>
              {notice.output && (
                <details>
                  <summary>{t("apps.error.output")}</summary>
                  <pre className="mono">{notice.output}</pre>
                </details>
              )}
            </div>
          )}
          <div className="section-header">
            <h4>{t("apps.list.title")}</h4>
            <div className="dialog-actions" style={{ marginTop: 0 }}>
              <button type="button" className="install-btn" disabled={working || data.helper !== "ready"} onClick={() => setAdding(true)} title={rt && !(rt.installed && rt.compose) ? t("apps.add.needRuntime") : undefined}>
                {t("apps.add")}
              </button>
              <button type="button" className="install-btn" disabled={working || data.helper !== "ready"} onClick={() => setBuilding(true)} title={rt && !(rt.installed && rt.compose) ? t("apps.add.needRuntime") : undefined}>
                {t("apps.automated.add")}
              </button>
            </div>
          </div>
          {data.apps.length === 0 ? (
            <p>{t("apps.list.empty")}</p>
          ) : (
            <AppsTable
              apps={data.apps}
              disabled={working || data.helper !== "ready"}
              onControl={(a, action) => void run(`${action}:${a.id}`, () => controlApp(a.id, action, node), "")}
              onRemove={setRemoving}
              node={node}
              onRequest={setRequesting}
            />
          )}
        </>
      )}
      {confirmRuntime && rt && (
        <RuntimeConfirm
          rt={rt}
          onClose={() => setConfirmRuntime(false)}
          onYes={() => {
            setConfirmRuntime(false);
            void run("runtime", () => installAppsRuntime(node), t("apps.runtime.installed"));
          }}
        />
      )}
      {adding && (
        <CustomDialog
          node={node}
          onClose={() => setAdding(false)}
          onInstalled={(name) => {
            setAdding(false);
            setNotice({ kind: "done", text: t("apps.custom.done", { name }) });
            void load();
          }}
        />
      )}
      {requesting && <StoreRequestDialog meta={requesting} onClose={() => setRequesting(null)} />}
      {removing && (
        <RemoveDialog
          app={removing}
          onClose={() => setRemoving(null)}
          onYes={(del) => {
            const a = removing;
            setRemoving(null);
            void run(`remove:${a.id}`, async () => {
              const r = await removeApp(a.id, del, node);
              forgetAutomatedMeta(node, a.id);
              return r;
            }, "");
          }}
        />
      )}
    </section>
  );
}

function RuntimeCard({ rt, disabled, busy, onInstall, onRefresh }: { rt: AppsRuntime; disabled: boolean; busy: string | null; onInstall: () => void; onRefresh: () => void }) {
  const t = useT();
  let tone: "ok" | "warn" = "warn";
  let text: string;
  const v = rt.version ?? "?";
  const c = rt.compose_version ?? "?";
  if (rt.ready) {
    tone = "ok";
    text = t("apps.runtime.ready", { version: v, compose: c });
  } else if (!rt.installed) {
    text = rt.podman ? t("apps.runtime.podman") : t("apps.runtime.missingDocker");
  } else if (!rt.compose) {
    text = t("apps.runtime.missingCompose", { version: v });
  } else if (!rt.checked) {
    text = t("apps.runtime.notChecked", { version: v, compose: c });
  } else {
    text = t("apps.runtime.daemonDown", { version: v });
  }
  const canInstall = !rt.installed || !rt.compose;
  return (
    <div className={`apps-runtime ${tone}`} role="group" aria-label={t("apps.runtime.title")}>
      <span className="ws-section-title">{t("apps.runtime.title")}</span>
      <p>{text}</p>
      {canInstall && !rt.install.supported && <p className="muted">{t("apps.runtime.unsupported", { distro: rt.install.distro || "?" })}</p>}
      <div className="dialog-actions">
        {canInstall && rt.install.supported && (
          <button type="button" className="primary" disabled={disabled} aria-busy={busy === "runtime"} onClick={onInstall}>
            {rt.installed ? t("apps.runtime.installCompose") : t("apps.runtime.install")}
          </button>
        )}
        <button type="button" disabled={disabled} aria-busy={busy === "refresh"} onClick={onRefresh}>
          {t("apps.refresh")}
        </button>
      </div>
    </div>
  );
}

function RuntimeConfirm({ rt, onClose, onYes }: { rt: AppsRuntime; onClose: () => void; onYes: () => void }) {
  const t = useT();
  return (
    <Modal labelId="apps-runtime-title" onClose={onClose}>
      <h3 id="apps-runtime-title">{t("apps.runtime.confirmTitle")}</h3>
      <p>{t("apps.runtime.confirmBody", { distro: rt.install.distro || "?", manager: rt.install.manager || "?" })}</p>
      <ul className="mono">
        {!rt.installed && (rt.install.packages ?? []).map((p) => <li key={p}>{p}</li>)}
        {!rt.compose && <li>{t("apps.runtime.confirmCompose", { packages: (rt.install.compose_packages ?? []).join(", ") })}</li>}
      </ul>
      <div className="dialog-actions">
        <button type="button" className="primary" onClick={onYes}>
          {t("apps.runtime.confirmYes")}
        </button>
        <button type="button" onClick={onClose}>
          {t("apps.custom.cancel")}
        </button>
      </div>
    </Modal>
  );
}

function AppsTable({ apps, disabled, onControl, onRemove, node, onRequest }: { apps: AppsApp[]; disabled: boolean; onControl: (a: AppsApp, action: "start" | "stop" | "restart") => void; onRemove: (a: AppsApp) => void; node: string; onRequest: (m: AutomatedMeta) => void }) {
  const t = useT();
  return (
    <table className="cards">
      <thead>
        <tr>
          <th>{t("apps.column.app")}</th>
          <th>{t("apps.column.state")}</th>
          <th>{t("apps.column.ports")}</th>
          <th>{t("apps.column.actions")}</th>
        </tr>
      </thead>
      <tbody>
        {apps.map((a) => {
          const name = a.title || a.id;
          const label = (action: "start" | "stop" | "restart" | "remove") => t("apps.action.of", { action: t(`apps.action.${action}` as MessageKey), name });
          const meta = loadAutomatedMeta(node, a.id);
          const sev = a.status === "running" ? "connected" : a.status === "stopped" ? "stale" : "offline";
          return (
            <tr key={a.id}>
              <td data-label={t("apps.column.app")} className="mono">
                {name}
                {a.custom && <span className="seg-count"> {meta ? t("apps.automated.chip") : t("apps.custom.chip")}</span>}
              </td>
              <td data-label={t("apps.column.state")}>
                <span className={`status-pill ${sev}`}>{t(`apps.state.${a.status}` as MessageKey)}</span>
              </td>
              <td data-label={t("apps.column.ports")} className="mono">
                {(a.ports ?? []).length === 0 ? "–" : (a.ports ?? []).map((p) => <div key={`${p.service}${portText(p)}`}>{portText(p)}</div>)}
              </td>
              <td data-label={t("apps.column.actions")}>
                <div className="dialog-actions">
                  {a.status !== "running" && (
                    <button type="button" className="install-btn" disabled={disabled} aria-label={label("start")} onClick={() => onControl(a, "start")}>
                      {t("apps.action.start")}
                    </button>
                  )}
                  {a.status !== "stopped" && a.status !== "missing" && (
                    <button type="button" className="install-btn" disabled={disabled} aria-label={label("stop")} onClick={() => onControl(a, "stop")}>
                      {t("apps.action.stop")}
                    </button>
                  )}
                  {a.status !== "stopped" && a.status !== "missing" && (
                    <button type="button" className="install-btn" disabled={disabled} aria-label={label("restart")} onClick={() => onControl(a, "restart")}>
                      {t("apps.action.restart")}
                    </button>
                  )}
                  {meta && (
                    <button type="button" className="install-btn" aria-label={t("apps.store.request.of", { name })} onClick={() => onRequest(meta)}>
                      {t("apps.store.request")}
                    </button>
                  )}
                  <button type="button" className="install-btn danger-ghost" disabled={disabled} aria-label={label("remove")} onClick={() => onRemove(a)}>
                    {t("apps.action.remove")}
                  </button>
                </div>
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

function CustomDialog({ node, onClose, onInstalled }: { node: string; onClose: () => void; onInstalled: (name: string) => void }) {
  const t = useT();
  const [name, setName] = useState("");
  const [compose, setCompose] = useState("");
  const [checked, setChecked] = useState<{ name: string; compose: string; result: AppsCheck } | null>(null);
  const [working, setWorking] = useState<"check" | "install" | null>(null);
  const [error, setError] = useState<{ text: string; output: string } | null>(null);

  const fresh = checked !== null && checked.name === name && checked.compose === compose;
  const nameOK = NAME_RE.test(name);

  const check = async () => {
    setWorking("check");
    setError(null);
    try {
      setChecked({ name, compose, result: await checkCustomApp(name, compose, undefined, node) });
    } catch (err) {
      setError(appsErrorText(t, err));
    }
    setWorking(null);
  };
  const install = async () => {
    setWorking("install");
    setError(null);
    try {
      await withDeadline(installCustomApp(name, compose, node), APPS_ANSWER_DEADLINE_MS);
      onInstalled(name);
      return;
    } catch (err) {
      setError(err instanceof NoAnswer ? { text: t("apps.noAnswer"), output: "" } : appsErrorText(t, err));
    }
    setWorking(null);
  };

  const result = fresh ? checked.result : null;
  return (
    <Modal labelId="apps-custom-title" onClose={working ? () => undefined : onClose} className="apps-custom-dialog">
      <h3 id="apps-custom-title">{t("apps.custom.title")}</h3>
      <p>{t("apps.custom.intro")}</p>
      <label>
        {t("apps.custom.name")}
        <input value={name} onChange={(e) => setName(e.target.value)} spellCheck={false} autoComplete="off" aria-describedby="apps-name-hint" disabled={working !== null} />
      </label>
      <p id="apps-name-hint" className="hint">
        {t("apps.custom.nameHint")}
      </p>
      <label>
        {t("apps.custom.compose")}
        <textarea className="mono" rows={14} value={compose} onChange={(e) => setCompose(e.target.value)} spellCheck={false} disabled={working !== null} />
      </label>
      {checked && !fresh && <p role="status" className="hint">{t("apps.custom.edited")}</p>}
      {result && <CheckResult t={t} result={result} />}
      {error && (
        <div role="alert" className="notice error">
          <p>{error.text}</p>
          {error.output && (
            <details>
              <summary>{t("apps.error.output")}</summary>
              <pre className="mono">{error.output}</pre>
            </details>
          )}
        </div>
      )}
      <div className="dialog-actions">
        <button type="button" disabled={working !== null || !nameOK || compose.trim() === ""} aria-busy={working === "check"} onClick={() => void check()}>
          {working === "check" ? t("apps.custom.checking") : t("apps.custom.check")}
        </button>
        <button type="button" className="primary" disabled={working !== null || !result?.ok} aria-busy={working === "install"} onClick={() => void install()}>
          {working === "install" ? t("apps.custom.installing") : t("apps.custom.install")}
        </button>
        <button type="button" disabled={working === "install"} onClick={onClose}>
          {t("apps.custom.cancel")}
        </button>
      </div>
    </Modal>
  );
}

function RemoveDialog({ app, onClose, onYes }: { app: AppsApp; onClose: () => void; onYes: (deleteData: boolean) => void }) {
  const t = useT();
  const [del, setDel] = useState(false);
  const [typed, setTyped] = useState("");
  const ok = !del || typed === app.id;
  return (
    <Modal labelId="apps-remove-title" onClose={onClose}>
      <h3 id="apps-remove-title">{t("apps.remove.title", { name: app.title || app.id })}</h3>
      <p>{t("apps.remove.body")}</p>
      <label>
        <input type="radio" name="apps-data" checked={!del} onChange={() => setDel(false)} /> {t("apps.remove.keep", { name: app.id })}
      </label>
      <label>
        <input type="radio" name="apps-data" checked={del} onChange={() => setDel(true)} /> {t("apps.remove.delete")}
      </label>
      {del && (
        <label>
          {t("apps.remove.type", { name: app.id })}
          <input value={typed} onChange={(e) => setTyped(e.target.value)} spellCheck={false} autoComplete="off" />
        </label>
      )}
      <div className="dialog-actions">
        <button type="button" className="danger solid" disabled={!ok} onClick={() => onYes(del)}>
          {t("apps.remove.yes")}
        </button>
        <button type="button" onClick={onClose}>
          {t("apps.remove.cancel")}
        </button>
      </div>
    </Modal>
  );
}
