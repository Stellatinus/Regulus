import { useCallback, useEffect, useRef, useState } from "react";
import { can, controlApp, fetchAgents, fetchApps, installAppsRuntime, refreshApps, removeApp, type Agent, type AppsApp, type AppsOverview } from "../api";
import { useT } from "../i18n";
import { useSession } from "../session";
import { Button, Notice, PageHeader, Select } from "../components";
import { AutomatedAppBuilder } from "../AutomatedApp";
import { forgetAutomatedMeta, type AutomatedMeta } from "../automatedApps";
import { StoreRequestDialog } from "../StoreRequest";
import { APPS_ANSWER_DEADLINE_MS, appsErrorText, findingText, NoAnswer, withDeadline } from "../AppsShared";
import { AppsTable } from "./AppsTable";
import { CustomDialog } from "./CustomDialog";
import { RemoveDialog } from "./RemoveDialog";
import { RuntimeCard, RuntimeConfirm } from "./RuntimeCard";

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
      <PageHeader level={3} muted id="apps-heading" title={t("apps.title")} subtitle={t("apps.subtitle")} />
      {servers.length > 1 && (
        <label className="apps-node">
          {t("apps.node.label")}{" "}
          <Select value={node} onChange={(e) => chooseNode(e.target.value)} disabled={working}>
            {servers.map((s) => {
              const isHub = s.role === "hub";
              const label = s.name || s.hostname || s.id;
              return (
                <option key={s.id} value={isHub ? "" : s.id}>
                  {isHub ? t("apps.node.hub", { name: label }) : label}
                </option>
              );
            })}
          </Select>
        </label>
      )}
      {state.kind === "loading" && <Notice kind="success">{t("apps.loading")}</Notice>}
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
          <PageHeader level={4} title={t("apps.list.title")} actions={
            <div className="dialog-actions" style={{ marginTop: 0 }}>
                  <Button className="install-btn" disabled={working || data.helper !== "ready"} onClick={() => setAdding(true)} title={rt && !(rt.installed && rt.compose) ? t("apps.add.needRuntime") : undefined}>
                    {t("apps.add")}
                  </Button>
                  <Button className="install-btn" disabled={working || data.helper !== "ready"} onClick={() => setBuilding(true)} title={rt && !(rt.installed && rt.compose) ? t("apps.add.needRuntime") : undefined}>
                    {t("apps.automated.add")}
                  </Button>
                </div>
          } />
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
