import { useEffect, useRef, useState } from "react";
import {
  ApiError,
  can,
  fetchPlugins,
  fetchStoreProgress,
  notifyPluginsChanged,
  removeStorePlugin,
  type StoreProgress,
  type PluginsStatus,
  type PluginStatus,
} from "./api";
import { formatAgo } from "./format";
import { useT, type MessageKey } from "./i18n";
import { usePluginsVersion } from "./live";
import { useSession } from "./session";
import { stepText, storeErrorText, STORE_INSTALL_PERMISSION } from "./store";
import { Button, Dialog, Notice, StatusBadge, type StatusState, Table } from "./components";
import { errorMessage } from "./useApiList";

// A burst of changes (a plugin that keeps crashing at start) is read once:
// the page waits this long after a change before asking the hub.
export const RELOAD_DELAY_MS = 250;

type State =
  | { kind: "loading" }
  | { kind: "error"; message: string }
  | { kind: "ready"; data: PluginsStatus };

const STATE_LABEL: Record<string, MessageKey> = {
  starting: "plugins.state.starting",
  running: "plugins.state.running",
  restarting: "plugins.state.restarting",
  failed: "plugins.state.failed",
  incompatible: "plugins.state.incompatible",
  stopped: "plugins.state.stopped",
  loaded: "plugins.state.loaded",
  invalid: "plugins.state.invalid",
  unmet: "plugins.state.unmet",
};

const STATE_HINT: Record<string, MessageKey> = {
  failed: "plugins.state.failedHint",
  incompatible: "plugins.state.incompatibleHint",
  invalid: "plugins.state.invalidHint",
  unmet: "plugins.state.unmetHint",
};

// The badge colour of a state (styles.css .status.*).
const STATE_CLASS: Record<string, StatusState> = {
  starting: "warn",
  running: "ok",
  restarting: "warn",
  failed: "failed",
  incompatible: "failed",
  stopped: "off",
  loaded: "ok",
  invalid: "failed",
  unmet: "incompatible",
};

// PluginsPage shows the state of the plugins of the hub (#262; plugins live on
// the hubs only, never on a server, #496 and #535), and the directories that
// are not usable plugins (state "invalid", #319). It loads them once, then again
// whenever the live stream says they may have changed ("plugins.changed", a
// snapshot after a reconnection, a server that comes or goes): no polling.
export function PluginsPage() {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const version = usePluginsVersion();
  const [state, setState] = useState<State>({ kind: "loading" });
  const loadedOnce = useRef(false);
  // Reads the list again after a removal (the live stream would, too).
  const [reload, setReload] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    const load = () =>
      fetchPlugins(controller.signal).then(
        (data) => {
          loadedOnce.current = true;
          setState({ kind: "ready", data });
        },
        (err: unknown) => {
          if (controller.signal.aborted) return;
          if (err instanceof ApiError && err.status === 401) return expired?.();
          // Keep the list on screen when a reading fails (#692).
          setState((prev) => (prev.kind === "ready" ? prev : { kind: "error", message: errorMessage(err) }));
        },
      );
    // The first load is at once; a reload waits for the burst to end. A newer
    // change cancels a reload that has not answered yet.
    const timer = setTimeout(
      () => void load(),
      loadedOnce.current ? RELOAD_DELAY_MS : 0,
    );
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [expired, version, reload]);

  return (
    <section aria-labelledby="plugins-heading">
      <h2 id="plugins-heading">{t("plugins.title")}</h2>
      {state.kind === "loading" && <p>{t("plugins.loading")}</p>}
      {state.kind === "error" && (
        <Notice kind="error">{t("plugins.loadError", { message: state.message })}</Notice>
      )}
      {state.kind === "ready" && (
        <section className="panel">
          {!state.data.hub.enabled ? (
            <p>{t("plugins.hub.off")}</p>
          ) : state.data.hub.problem ? (
            <p className="notice error">
              {t("plugins.hub.problem", { problem: state.data.hub.problem })}
            </p>
          ) : state.data.hub.plugins.length === 0 ? (
            <p>
              {t("plugins.hub.none")}{" "}
              <a href="#/plugins/store">{t("plugins.hub.openStore")}</a>
            </p>
          ) : (
            <PluginTable plugins={state.data.hub.plugins} canManage={can(session?.user, STORE_INSTALL_PERMISSION)} onRemoved={() => setReload((n) => n + 1)} />
          )}
        </section>
      )}
    </section>
  );
}

// A removal asks first (a second step, never one click), then makes the same
// call as Remove in the Store (#573) and shows the same steps (#530). The hub
// decides whether it is allowed: a refusal is shown as it is and nothing
// changes (#596).
function PluginTable({ plugins, canManage, onRemoved }: { plugins: PluginStatus[]; canManage: boolean; onRemoved: () => void }) {
  const t = useT();
  const [asking, setAsking] = useState<PluginStatus | null>(null);
  const [removing, setRemoving] = useState<string | null>(null);
  const [progress, setProgress] = useState<StoreProgress | null>(null);
  const [notice, setNotice] = useState<{ kind: "done" | "error"; text: string } | null>(null);

  // While a removal runs, ask the hub which step it is at.
  useEffect(() => {
    if (!removing) return;
    let stopped = false;
    const timer = setInterval(() => {
      fetchStoreProgress().then(
        (r) => !stopped && setProgress(r && typeof r === "object" && r.progress ? r.progress : null),
        () => undefined,
      );
    }, 1000);
    return () => {
      stopped = true;
      clearInterval(timer);
    };
  }, [removing]);

  const remove = async (p: PluginStatus) => {
    setAsking(null);
    setRemoving(p.id);
    setProgress(null);
    setNotice(null);
    try {
      await removeStorePlugin(p.id);
      setNotice({ kind: "done", text: t("store.done.remove", { name: p.id }) });
      notifyPluginsChanged();
      onRemoved();
    } catch (err) {
      setNotice({ kind: "error", text: t("store.removeFailed", { message: storeErrorText(t, err) }) });
    } finally {
      setRemoving(null);
    }
  };

  return (
    <>
      {removing && (
        <div role="status" aria-busy="true">
          <p className="muted">{t("store.working.remove", { name: removing })}</p>
          <p className="muted">{stepText(t, progress)}</p>
        </div>
      )}
      {notice && (
        <p role={notice.kind === "error" ? "alert" : "status"} className={notice.kind === "error" ? "notice error" : "muted"}>
          {notice.text}
        </p>
      )}
      <PluginRows plugins={plugins} canManage={canManage} busy={removing !== null} onAskRemove={setAsking} />
      {asking && (
        <Dialog
          title={t("store.confirmRemove.title", { name: asking.id })}
          description={t("store.confirmRemove.body", { name: asking.id })}
          onClose={() => setAsking(null)}
          cancelLabel={t("store.confirmRemove.no")}
          danger="solid"
          submitLabel={t("store.confirmRemove.yes", { name: asking.id })}
          onConfirm={() => void remove(asking)}
        >
          <p className="muted">{t("plugins.remove.refusal")}</p>
        </Dialog>
      )}
    </>
  );
}

function PluginRows({ plugins, canManage, busy, onAskRemove }: { plugins: PluginStatus[]; canManage: boolean; busy: boolean; onAskRemove: (p: PluginStatus) => void }) {
  const t = useT();
  return (
    <Table
      rows={plugins}
      rowKey={(p) => p.id}
      columns={[
        { key: "plugin", header: t("plugins.column.plugin"), className: "mono", render: (p) => p.id },
        { key: "version", header: t("plugins.column.version"), className: "mono", render: (p) => p.version },
        {
          key: "state",
          header: t("plugins.column.state"),
          render: (p) => {
            const label = STATE_LABEL[p.state];
            const hintKey = STATE_HINT[p.state];
            const hint = hintKey ? t(hintKey) : "";
            return (
              <StatusBadge state={STATE_CLASS[p.state] ?? "off"} title={hint || undefined}>
                {label ? t(label) : p.state}
              </StatusBadge>
            );
          },
        },
        { key: "restarts", header: t("plugins.column.restarts"), render: (p) => p.restarts },
        { key: "since", header: t("plugins.column.since"), render: (p) => (p.since ? formatAgo(p.since, undefined, t) : "–") },
        {
          key: "lastError",
          header: t("plugins.column.lastError"),
          className: "wrap",
          render: (p) => {
            const hintKey = STATE_HINT[p.state];
            const hint = hintKey ? t(hintKey) : "";
            return (
              <>
                {p.last_error || "–"}
                {p.last_error && (
                  <div className="hint">{t("plugins.ownWords")}</div>
                )}
                {hint && <div className="hint">{hint}</div>}
              </>
            );
          },
        },
        ...(canManage
          ? [
              {
                key: "actions",
                header: t("plugins.column.actions"),
                render: (p: PluginStatus) => (
                  <Button className="install-btn danger-ghost" disabled={busy} aria-label={`${t("store.remove")}: ${p.id}`} onClick={() => onAskRemove(p)}>
                    {t("store.remove")}
                  </Button>
                ),
              },
            ]
          : []),
      ]}
    />
  );
}
