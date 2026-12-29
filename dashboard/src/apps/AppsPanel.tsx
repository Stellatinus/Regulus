import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError, can, controlApp, fetchAgents, fetchApps, fetchAppsRuntimes, installAppsRuntime, refreshApps, removeApp, setAppUpdatePolicy, updateStoreApp, type Agent, type AppsApp, type AppsNodeRuntime, type AppsOverview } from "../api";
import { useT, type MessageKey } from "../i18n";
import { useSession } from "../session";
import { Button, Dialog, DialogActions, Notice, PageHeader, Select, Field, StatusBadge, Text } from "../components";
import { useConnection } from "../live";
import { AutomatedAppBuilder } from "./builder";
import { forgetAutomatedMeta, type AutomatedMeta } from "../automatedApps";
import { StoreRequestDialog } from "../StoreRequest";
import { APPS_ANSWER_DEADLINE_MS, appsErrorText, findingText, NoAnswer, withDeadline } from "../AppsShared";
import { AppCards } from "./AppCards";
import { NoDockerNotice } from "./NoDockerNotice";
import { CustomDialog } from "./CustomDialog";
import { RemoveDialog } from "./RemoveDialog";
import { RuntimeCard, RuntimeConfirm } from "./RuntimeCard";

// Over 300 lines on purpose: the runtime, the installed apps and their actions follow one
// loaded state and one running operation.

// The Apps panel of the Services page (#740): the container runtime (Docker),
// the installed apps with Start, Stop, Restart and Remove, and a custom app
// from the administrator's own Compose file. The hub does the work through a
// root helper; this page only asks, and shows what the hub says (docs/apps.md).

export const APPS_PERMISSION = "apps.manage";

// While an install of the runtime runs (the hub keeps that, #796) the page asks
// the overview this often, so the end shows with no button to press.
export const APPS_FOLLOW_MS = 3000;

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
  const [updating, setUpdating] = useState<AppsApp | null>(null);
  const [reinstalling, setReinstalling] = useState<AppsApp | null>(null);
  // The builder of an automated app takes the place of the panel (#812); the Store
  // request is a dialog over the list (#813).
  const [building, setBuilding] = useState(false);
  const [requesting, setRequesting] = useState<AutomatedMeta | null>(null);
  // The server the page is about: "" is the hub's own machine.
  const [node, setNode] = useState("");
  const [servers, setServers] = useState<Agent[]>([]);
  const looked = useRef(false);
  // What every connected machine has, for the blue notice (#795).
  const [nodes, setNodes] = useState<AppsNodeRuntime[]>([]);
  const connection = useConnection();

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

  const loadNodes = useCallback(
    (signal?: AbortSignal) =>
      fetchAppsRuntimes(signal).then(
        (r) => setNodes(Array.isArray(r?.nodes) ? r.nodes : []),
        () => undefined, // the notice is a help: without it the page works as before
      ),
    [],
  );
  useEffect(() => {
    if (!allowed) return;
    const c = new AbortController();
    void loadNodes(c.signal);
    return () => c.abort();
  }, [allowed, loadNodes, connection]);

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

  // An install that runs is followed until it ends, wherever it was started: a
  // reload, a second browser, a second administrator (#796). When it ends the
  // helper is asked about the daemon, so the card says ready only after that.
  const installing = data?.runtime_op?.state === "running";
  useEffect(() => {
    if (!installing || !allowed) return;
    let stop = false;
    const timer = setInterval(() => {
      fetchApps(undefined, node).then(
        (next) => {
          if (stop) return;
          apply(next);
          if (next.runtime_op?.state !== "running") {
            looked.current = false;
            void loadNodes();
          }
        },
        () => undefined,
      );
    }, APPS_FOLLOW_MS);
    return () => {
      stop = true;
      clearInterval(timer);
    };
  }, [installing, allowed, node, apply, loadNodes]);

  // One change at a time: show that it works, then what it did.
  const run = async (what: string, job: () => Promise<unknown>, done: string) => {
    setBusy(what);
    setNotice(null);
    try {
      await withDeadline(job(), APPS_ANSWER_DEADLINE_MS);
      if (done) setNotice({ kind: "done", text: done });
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
    void loadNodes();
    setBusy(null);
  };

  const toggleConfirm = async (a: AppsApp, confirm: boolean) => {
    setBusy(`policy:${a.id}`);
    setNotice(null);
    try {
      await setAppUpdatePolicy(a.id, confirm, node || undefined);
      apply(await fetchApps(undefined, node));
    } catch (err) {
      const e = appsErrorText(t, err);
      setNotice({ kind: "error", text: e.text, output: e.output });
    } finally {
      setBusy(null);
    }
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
  const op = data?.runtime_op;
  const opFailedText = op?.state === "failed" ? appsErrorText(t, new ApiError(500, op.message ?? "", op.code, undefined, undefined, { ...(op.args ?? {}), helper_code: op.helper_code ?? "" })).text : undefined;
  // The section is a title over a grid of cards, like Plugins (#794): no card
  // around it. The actions of the section are in its head.
  return (
    <section className="apps-panel" aria-labelledby="apps-heading">
      <PageHeader
        level={2}
        id="apps-heading"
        title={t("apps.title")}
        count={data ? data.apps.length : undefined}
        subtitle={t("apps.subtitle")}
        actions={
          data && (
            <DialogActions flush>
              <Button className="install-btn" disabled={working || installing || data.helper !== "ready"} onClick={() => setAdding(true)} title={rt && !(rt.installed && rt.compose) ? t("apps.add.needRuntime") : undefined}>
                {t("apps.add")}
              </Button>
              <Button className="install-btn" disabled={working || installing || data.helper !== "ready"} onClick={() => setBuilding(true)} title={rt && !(rt.installed && rt.compose) ? t("apps.add.needRuntime") : undefined}>
                {t("apps.automated.add")}
              </Button>
            </DialogActions>
          )
        }
      />
      <NoDockerNotice nodes={nodes} servers={servers} onOpen={chooseNode} />
      {servers.length > 1 && (
        <Field layout="inline" label={t("apps.node.label")}>
          <Select
            value={node}
            onChange={(e) => chooseNode(e.target.value)}
            disabled={working}
            options={servers.map((s) => {
              const isHub = s.role === "hub";
              const label = s.name || s.hostname || s.id;
              return { value: isHub ? "" : s.id, label: isHub ? t("apps.node.hub", { name: label }) : label };
            })}
          />
        </Field>
      )}
      {state.kind === "loading" && <Notice kind="success">{t("apps.loading")}</Notice>}
      {state.kind === "error" && <Notice kind="error" box as="p" role="alert">{t("apps.loadError", { message: state.message })}</Notice>}
      {data && (
        <>
          {data.helper === "helper_missing" && <Notice kind="error" box as="p" role="alert">{t(node ? "apps.helperMissingNode" : "apps.helperMissing")}</Notice>}
          {data.helper === "node_offline" && <Notice kind="error" box as="p" role="alert">{t("apps.error.node_offline")}</Notice>}
          {data.helper === "agent_too_old" && <Notice kind="error" box as="p" role="alert">{t("apps.error.agent_too_old")}</Notice>}
          {rt && (
            <RuntimeCard
              rt={rt}
              op={op}
              opFailedText={opFailedText}
              disabled={working || data.helper !== "ready"}
              busy={busy}
              onInstall={() => setConfirmRuntime(true)}
              onRefresh={() => void refresh()}
            />
          )}
          {working && busy !== "refresh" && !busy?.startsWith("policy:") && <Text as="p" tone="muted" role="status" aria-busy="true">{t("apps.working")}</Text>}
          {notice && (
            <Notice kind={notice.kind === "error" ? "error" : "info"} box>
              <p>{notice.text}</p>
              {notice.output && (
                <details>
                  <summary>{t("apps.error.output")}</summary>
                  <Text as="pre" mono>{notice.output}</Text>
                </details>
              )}
            </Notice>
          )}
          {data.apps.length === 0 ? (
            <p>{t("apps.list.empty")}</p>
          ) : (
            <AppCards
              apps={data.apps}
              disabled={working || data.helper !== "ready"}
              onControl={(a, action) => void run(`${action}:${a.id}`, () => controlApp(a.id, action, node), t(`apps.done.${action}` as MessageKey, { name: a.title || a.id }))}
              onRemove={setRemoving}
              node={node}
              address={data.address}
              onRequest={setRequesting}
              onUpdate={setUpdating}
              onReinstall={setReinstalling}
              onToggleUpdateConfirm={(a, confirm) => void toggleConfirm(a, confirm)}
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
          otherApps={data?.apps}
          onClose={() => setRemoving(null)}
          onYes={(del) => {
            const a = removing;
            setRemoving(null);
            void run(
              `remove:${a.id}`,
              async () => {
                const r = await removeApp(a.id, del, node);
                forgetAutomatedMeta(node, a.id);
                return r;
              },
              t(del ? "apps.done.removeWithData" : "apps.done.remove", { name: a.title || a.id }),
            );
          }}
        />
      )}
      {updating && updating.update_available && (
        <Dialog
          title={t("apps.update.dialogTitle", { name: updating.title || updating.id })}
          description={t("apps.update.dialogBody", {
            name: updating.title || updating.id,
            from: updating.version || "—",
            to: updating.update_available,
          })}
          onClose={() => setUpdating(null)}
          cancelLabel={t("apps.update.dialogCancel")}
          submitLabel={t("apps.update.dialogYes")}
          onConfirm={() => {
            const a = updating;
            const to = a.update_available!;
            setUpdating(null);
            void run(
              `update:${a.id}`,
              () => updateStoreApp(a.id, { version: to, node: node || undefined }),
              t("apps.done.update", { name: a.title || a.id, version: to }),
            );
          }}
        >
          {updating.update_images && updating.update_images.length > 0 && (
            <div className="prereq-block">
              <span className="prereq-label">{t("store.apps.confirmImages")}</span>
              <ul className="plain">
                {updating.update_images.map((i) => (
                  <li key={i}>
                    <StatusBadge variant="tag" as="code">{i}</StatusBadge>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {updating.update_permissions && updating.update_permissions.length > 0 && (
            <div className="prereq-block">
              <span className="prereq-label">{t("store.apps.confirmPermissions")}</span>
              <div className="prereq-pills">
                {updating.update_permissions.map((p) => (
                  <StatusBadge key={p} variant="tag">
                    {p}
                  </StatusBadge>
                ))}
              </div>
            </div>
          )}
        </Dialog>
      )}
      {reinstalling && (
        <Dialog
          title={t("apps.reinstall.dialogTitle", { name: reinstalling.title || reinstalling.id })}
          description={t("apps.reinstall.dialogBody", { name: reinstalling.title || reinstalling.id })}
          onClose={() => setReinstalling(null)}
          cancelLabel={t("apps.update.dialogCancel")}
          submitLabel={t("apps.reinstall.dialogYes")}
          onConfirm={() => {
            const a = reinstalling;
            setReinstalling(null);
            void run(
              `reinstall:${a.id}`,
              () => updateStoreApp(a.id, { version: a.version || undefined, reinstall: true, node: node || undefined }),
              t("apps.done.reinstall", { name: a.title || a.id }),
            );
          }}
        />
      )}
    </section>
  );
}
