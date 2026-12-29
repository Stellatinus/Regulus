import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ApiError, can, controlApp, fetchAgents, fetchApps, fetchAppsRuntimes, installAppsRuntime, refreshApps, removeApp, setAppUpdatePolicy, updateStoreApp, type Agent, type AppsApp, type AppsNodeRuntime, type AppsOverview } from "../api";
import { useT, type MessageKey } from "../i18n";
import { useSession } from "../session";
import { Button, Dialog, DialogActions, Notice, PageHeader, Select, Field, StatusBadge, Text } from "../components";
import { useConnection } from "../live";
import { AutomatedAppBuilder } from "./builder";
import { forgetAutomatedMeta, type AutomatedMeta } from "../automatedApps";
import { StoreRequestDialog } from "../StoreRequest";
import { APPS_ANSWER_DEADLINE_MS, appsErrorText, findingText, NoAnswer, withDeadline } from "../AppsShared";
import { AppCards, type AppCardEntry } from "./AppCards";
import { AppSettingsDialog } from "./AppSettingsDialog";
import { NoDockerNotice } from "./NoDockerNotice";
import { CustomDialog } from "./CustomDialog";
import { RemoveDialog } from "./RemoveDialog";
import { RuntimeCard, RuntimeConfirm } from "./RuntimeCard";

// Over 300 lines on purpose: the runtime, the installed apps across nodes and
// their actions follow one loaded state and one running operation.

// The Apps panel of the Services page (#740, #1430): the container runtime (Docker),
// the installed apps across all connected servers with Start, Stop, Restart and Remove,
// and a custom app from the administrator's own Compose file. The hub does the work
// through a root helper; this page only asks, and shows what the hub says (docs/apps.md).

export const APPS_PERMISSION = "apps.manage";

// While an install of the runtime runs (the hub keeps that, #796) the page asks
// the overview this often, so the end shows with no button to press.
export const APPS_FOLLOW_MS = 3000;

// Re-exported: the texts of a refusal and of a finding live in AppsShared.
export { APPS_ANSWER_DEADLINE_MS, appsErrorText, findingText };

const ALL_NODES = "__all__";

type State = { kind: "loading" } | { kind: "error"; message: string } | { kind: "ready"; byNode: Record<string, AppsOverview> };

export function AppsPanel() {
  const t = useT();
  const session = useSession();
  const allowed = can(session?.user, APPS_PERMISSION);
  const [state, setState] = useState<State>({ kind: "loading" });
  const [busy, setBusy] = useState<string | null>(null); // what is being done, for the message
  const [notice, setNotice] = useState<{ kind: "done" | "error"; text: string; output?: string } | null>(null);
  const [confirmRuntime, setConfirmRuntime] = useState(false);
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<{ app: AppsApp; node: string } | null>(null);
  const [updating, setUpdating] = useState<{ app: AppsApp; node: string } | null>(null);
  const [settingsApp, setSettingsApp] = useState<{ app: AppsApp; node: string } | null>(null);
  const [reinstalling, setReinstalling] = useState<{ app: AppsApp; node: string } | null>(null);
  // The builder of an automated app takes the place of the panel (#812); the Store
  // request is a dialog over the list (#813).
  const [building, setBuilding] = useState(false);
  const [requesting, setRequesting] = useState<AutomatedMeta | null>(null);
  // The server filter: ALL_NODES shows every server's apps together (#1430);
  // "" is the hub's own machine.
  const [node, setNode] = useState(ALL_NODES);
  const [servers, setServers] = useState<Agent[]>([]);
  const [serversLoaded, setServersLoaded] = useState(false);
  const looked = useRef<Set<string>>(new Set());
  // What every connected machine has, for the blue notice (#795).
  const [nodes, setNodes] = useState<AppsNodeRuntime[]>([]);
  const connection = useConnection();

  const targetNodes = useMemo(
    () => (servers.length > 0 ? servers.map((s) => (s.role === "hub" ? "" : s.id)) : [""]),
    [servers],
  );
  const effectiveNode = servers.length > 1 ? node : (targetNodes[0] ?? "");
  const showingAll = effectiveNode === ALL_NODES;
  const activeNodes = useMemo(
    () => (showingAll ? targetNodes : [effectiveNode]),
    [showingAll, targetNodes, effectiveNode],
  );

  const serverLabelOf = useCallback(
    (n: string) => {
      const s = servers.find((x) => (x.role === "hub" ? "" : x.id) === n);
      if (!s) return n || t("apps.node.hub", { name: "Hub" });
      const label = s.name || s.hostname || s.id;
      return s.role === "hub" ? t("apps.node.hub", { name: label }) : label;
    },
    [servers, t],
  );

  const fetchActive = useCallback(
    async (signal?: AbortSignal): Promise<State> => {
      if (!showingAll) {
        try {
          const ov = await fetchApps(signal, effectiveNode);
          return { kind: "ready", byNode: { [effectiveNode]: ov } };
        } catch (err) {
          return { kind: "error", message: appsErrorText(t, err).text };
        }
      }
      const results = await Promise.allSettled(
        activeNodes.map(async (n) => [n, await fetchApps(signal, n)] as const),
      );
      const byNode: Record<string, AppsOverview> = {};
      let firstErr: unknown = null;
      for (const r of results) {
        if (r.status === "fulfilled") {
          byNode[r.value[0]] = r.value[1];
        } else if (!firstErr) {
          firstErr = r.reason;
        }
      }
      if (Object.keys(byNode).length === 0 && firstErr) {
        return { kind: "error", message: appsErrorText(t, firstErr).text };
      }
      return { kind: "ready", byNode };
    },
    [showingAll, effectiveNode, activeNodes, t],
  );

  const load = useCallback(async () => {
    setState(await fetchActive());
  }, [fetchActive]);

  useEffect(() => {
    if (!allowed || !serversLoaded) return;
    const c = new AbortController();
    fetchActive(c.signal).then((next) => {
      if (!c.signal.aborted) setState(next);
    });
    return () => c.abort();
  }, [allowed, serversLoaded, fetchActive]);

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
      (list) => {
        if (c.signal.aborted) return;
        setServers(Array.isArray(list) ? list.filter((a) => !a.update_only) : []);
        setServersLoaded(true);
      },
      () => {
        if (!c.signal.aborted) setServersLoaded(true);
      },
    );
    return () => c.abort();
  }, [allowed]);

  const chooseNode = (id: string) => {
    looked.current.clear();
    setNotice(null);
    setState({ kind: "loading" });
    setNode(id);
  };

  // The hub sees the docker program itself but only the root helper can ask the
  // daemon, so the first time the page opens with the helper ready it asks.
  const byNode = state.kind === "ready" ? state.byNode : null;
  const data = !showingAll && byNode ? (byNode[effectiveNode] ?? null) : null;
  const refresh = useCallback(
    async (targetNode = effectiveNode) => {
      if (targetNode === ALL_NODES) return;
      setBusy("refresh");
      setNotice(null);
      try {
        const nextOv = await refreshApps(targetNode);
        setState((prev) => (prev.kind === "ready" ? { kind: "ready", byNode: { ...prev.byNode, [targetNode]: nextOv } } : { kind: "ready", byNode: { [targetNode]: nextOv } }));
      } catch (err) {
        const e = appsErrorText(t, err);
        setNotice({ kind: "error", text: e.text, output: e.output });
      } finally {
        setBusy(null);
      }
    },
    [effectiveNode, t],
  );
  useEffect(() => {
    if (!byNode) return;
    for (const n of activeNodes) {
      const ov = byNode[n];
      if (ov && ov.helper === "ready" && ov.runtime.installed && ov.runtime.compose && !ov.runtime.checked && !looked.current.has(n)) {
        looked.current.add(n);
        void refresh(n);
      }
    }
  }, [byNode, activeNodes, refresh]);

  // An install that runs is followed until it ends, wherever it was started: a
  // reload, a second browser, a second administrator (#796). When it ends the
  // helper is asked about the daemon, so the card says ready only after that.
  const installingNodes = useMemo(
    () => (byNode ? activeNodes.filter((n) => byNode[n]?.runtime_op?.state === "running") : []),
    [byNode, activeNodes],
  );
  const installing = installingNodes.length > 0;
  useEffect(() => {
    if (!installing || !allowed) return;
    let stop = false;
    const timer = setInterval(() => {
      void fetchActive().then((next) => {
        if (stop) return;
        setState(next);
        if (next.kind === "ready") {
          const stillRunning = activeNodes.some((n) => next.byNode[n]?.runtime_op?.state === "running");
          if (!stillRunning) {
            looked.current.clear();
            void loadNodes();
          }
        }
      });
    }, APPS_FOLLOW_MS);
    return () => {
      stop = true;
      clearInterval(timer);
    };
  }, [installing, allowed, fetchActive, activeNodes, loadNodes]);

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
      setState(await fetchActive());
    } catch {
      // the notice already says what happened; the list stays as it was
    }
    void loadNodes();
    setBusy(null);
  };

  const toggleConfirm = async (a: AppsApp, confirm: boolean, targetNode: string) => {
    setBusy(`policy:${targetNode}:${a.id}`);
    setNotice(null);
    try {
      await setAppUpdatePolicy(a.id, confirm, targetNode || undefined);
      setState(await fetchActive());
    } catch (err) {
      const e = appsErrorText(t, err);
      setNotice({ kind: "error", text: e.text, output: e.output });
    } finally {
      setBusy(null);
    }
  };

  const allItems = useMemo<AppCardEntry[]>(() => {
    if (!byNode) return [];
    const out: AppCardEntry[] = [];
    for (const n of activeNodes) {
      const ov = byNode[n];
      if (!ov) continue;
      const nodeLabel = servers.length > 1 ? serverLabelOf(n) : undefined;
      for (const a of ov.apps) {
        out.push({
          app: a,
          node: n,
          nodeLabel,
          address: ov.address,
          disabled: ov.helper !== "ready",
        });
      }
    }
    return out;
  }, [byNode, activeNodes, servers.length, serverLabelOf]);

  if (!allowed) return null;
  const dialogNode = showingAll ? (targetNodes[0] ?? "") : effectiveNode;
  if (building) {
    return (
      <AutomatedAppBuilder
        node={dialogNode}
        servers={servers}
        onClose={() => setBuilding(false)}
        onInstalled={(meta) => {
          setBuilding(false);
          if (!showingAll && meta.node !== effectiveNode) chooseNode(meta.node);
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
  const anyHelperReady = byNode ? activeNodes.some((n) => byNode[n]?.helper === "ready") : false;
  // The section is a title over a grid of cards, like Plugins (#794): no card
  // around it. The actions of the section are in its head.
  return (
    <section className="apps-panel" aria-labelledby="apps-heading">
      <PageHeader
        level={2}
        id="apps-heading"
        title={t("apps.title")}
        count={byNode ? allItems.length : undefined}
        subtitle={t("apps.subtitle")}
        actions={
          byNode && (
            <DialogActions flush>
              <Button className="install-btn" disabled={working || installing || !anyHelperReady} onClick={() => setAdding(true)} title={rt && !(rt.installed && rt.compose) ? t("apps.add.needRuntime") : undefined}>
                {t("apps.add")}
              </Button>
              <Button className="install-btn" disabled={working || installing || !anyHelperReady} onClick={() => setBuilding(true)} title={rt && !(rt.installed && rt.compose) ? t("apps.add.needRuntime") : undefined}>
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
            value={effectiveNode}
            onChange={(e) => chooseNode(e.target.value)}
            disabled={working}
            options={[
              { value: ALL_NODES, label: t("apps.node.all") },
              ...servers.map((s) => {
                const isHub = s.role === "hub";
                const label = s.name || s.hostname || s.id;
                return { value: isHub ? "" : s.id, label: isHub ? t("apps.node.hub", { name: label }) : label };
              }),
            ]}
          />
        </Field>
      )}
      {state.kind === "loading" && <Notice kind="success">{t("apps.loading")}</Notice>}
      {state.kind === "error" && <Notice kind="error" box as="p" role="alert">{t("apps.loadError", { message: state.message })}</Notice>}
      {byNode && (
        <>
          {data && data.helper === "helper_missing" && <Notice kind="error" box as="p" role="alert">{t(effectiveNode ? "apps.helperMissingNode" : "apps.helperMissing")}</Notice>}
          {data && data.helper === "node_offline" && <Notice kind="error" box as="p" role="alert">{t("apps.error.node_offline")}</Notice>}
          {data && data.helper === "agent_too_old" && <Notice kind="error" box as="p" role="alert">{t("apps.error.agent_too_old")}</Notice>}
          {rt && (
            <RuntimeCard
              rt={rt}
              op={op}
              opFailedText={opFailedText}
              disabled={working || data?.helper !== "ready"}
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
          {allItems.length === 0 ? (
            <p>{t("apps.list.empty")}</p>
          ) : (
            <AppCards
              items={allItems}
              disabled={working}
              onControl={(a, action, targetNode) => void run(`${action}:${targetNode}:${a.id}`, () => controlApp(a.id, action, targetNode), t(`apps.done.${action}` as MessageKey, { name: a.title || a.id }))}
              onRemove={(a, targetNode) => setRemoving({ app: a, node: targetNode })}
              onRequest={setRequesting}
              onUpdate={(a, targetNode) => setUpdating({ app: a, node: targetNode })}
              onSettings={(a, targetNode) => setSettingsApp({ app: a, node: targetNode })}
              onReinstall={(a, targetNode) => setReinstalling({ app: a, node: targetNode })}
              onToggleUpdateConfirm={(a, confirm, targetNode) => void toggleConfirm(a, confirm, targetNode)}
            />
          )}
        </>
      )}
      {settingsApp && (
        <AppSettingsDialog
          appId={settingsApp.app.id}
          appName={settingsApp.app.title || settingsApp.app.id}
          node={settingsApp.node || undefined}
          onClose={() => setSettingsApp(null)}
          onSaved={() => {
            setNotice({ kind: "done", text: t("apps.settings.saved") });
            void load();
          }}
        />
      )}
      {confirmRuntime && rt && (
        <RuntimeConfirm
          rt={rt}
          onClose={() => setConfirmRuntime(false)}
          onYes={() => {
            setConfirmRuntime(false);
            void run("runtime", () => installAppsRuntime(effectiveNode), t("apps.runtime.installed"));
          }}
        />
      )}
      {adding && (
        <CustomDialog
          node={dialogNode}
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
          app={removing.app}
          otherApps={byNode?.[removing.node]?.apps}
          onClose={() => setRemoving(null)}
          onYes={(del) => {
            const { app: a, node: targetNode } = removing;
            setRemoving(null);
            void run(
              `remove:${targetNode}:${a.id}`,
              async () => {
                const r = await removeApp(a.id, del, targetNode);
                forgetAutomatedMeta(targetNode, a.id);
                return r;
              },
              t(del ? "apps.done.removeWithData" : "apps.done.remove", { name: a.title || a.id }),
            );
          }}
        />
      )}
      {updating && updating.app.update_available && (
        <Dialog
          title={t("apps.update.dialogTitle", { name: updating.app.title || updating.app.id })}
          description={t("apps.update.dialogBody", {
            name: updating.app.title || updating.app.id,
            from: updating.app.version || "—",
            to: updating.app.update_available,
          })}
          onClose={() => setUpdating(null)}
          cancelLabel={t("apps.update.dialogCancel")}
          submitLabel={t("apps.update.dialogYes")}
          onConfirm={() => {
            const { app: a, node: targetNode } = updating;
            const to = a.update_available!;
            setUpdating(null);
            void run(
              `update:${targetNode}:${a.id}`,
              () => updateStoreApp(a.id, { version: to, node: targetNode || undefined }),
              t("apps.done.update", { name: a.title || a.id, version: to }),
            );
          }}
        >
          {updating.app.update_images && updating.app.update_images.length > 0 && (
            <div className="prereq-block">
              <span className="prereq-label">{t("store.apps.confirmImages")}</span>
              <ul className="plain">
                {updating.app.update_images.map((i) => (
                  <li key={i}>
                    <StatusBadge variant="tag" as="code">{i}</StatusBadge>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {updating.app.update_permissions && updating.app.update_permissions.length > 0 && (
            <div className="prereq-block">
              <span className="prereq-label">{t("store.apps.confirmPermissions")}</span>
              <div className="prereq-pills">
                {updating.app.update_permissions.map((p) => (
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
          title={t("apps.reinstall.dialogTitle", { name: reinstalling.app.title || reinstalling.app.id })}
          description={t("apps.reinstall.dialogBody", { name: reinstalling.app.title || reinstalling.app.id })}
          onClose={() => setReinstalling(null)}
          cancelLabel={t("apps.update.dialogCancel")}
          submitLabel={t("apps.reinstall.dialogYes")}
          onConfirm={() => {
            const { app: a, node: targetNode } = reinstalling;
            setReinstalling(null);
            void run(
              `reinstall:${targetNode}:${a.id}`,
              () => updateStoreApp(a.id, { version: a.version || undefined, reinstall: true, node: targetNode || undefined }),
              t("apps.done.reinstall", { name: a.title || a.id }),
            );
          }}
        />
      )}
    </section>
  );
}
