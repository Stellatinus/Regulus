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
import { usePluginsVersion } from "./LiveProvider";
import { useSession } from "./session";
import { stepText, storeErrorText, STORE_INSTALL_PERMISSION } from "./StorePage";
import { Modal } from "./components";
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
};

const STATE_HINT: Record<string, MessageKey> = {
  failed: "plugins.state.failedHint",
  incompatible: "plugins.state.incompatibleHint",
  invalid: "plugins.state.invalidHint",
};

// The badge colour of a state (styles.css .status.*).
const STATE_CLASS: Record<string, string> = {
  starting: "warn",
  running: "ok",
  restarting: "warn",
  failed: "failed",
  incompatible: "failed",
  stopped: "off",
  loaded: "ok",
  invalid: "failed",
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
          setState({ kind: "error", message: errorMessage(err) });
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
        <p role="alert">{t("plugins.loadError", { message: state.message })}</p>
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
        <Modal labelId="remove-plugin-title" onClose={() => setAsking(null)}>
          <h3 id="remove-plugin-title">{t("store.confirmRemove.title", { name: asking.id })}</h3>
          <p>{t("store.confirmRemove.body", { name: asking.id })}</p>
          <p className="muted">{t("plugins.remove.refusal")}</p>
          <div className="dialog-actions">
            <button type="button" onClick={() => setAsking(null)}>
              {t("store.confirmRemove.no")}
            </button>
            <button type="button" className="danger solid" onClick={() => void remove(asking)}>
              {t("store.confirmRemove.yes", { name: asking.id })}
            </button>
          </div>
        </Modal>
      )}
    </>
  );
}

function PluginRows({ plugins, canManage, busy, onAskRemove }: { plugins: PluginStatus[]; canManage: boolean; busy: boolean; onAskRemove: (p: PluginStatus) => void }) {
  const t = useT();
  return (
    <table className="cards">
      <thead>
        <tr>
          <th>{t("plugins.column.plugin")}</th>
          <th>{t("plugins.column.version")}</th>
          <th>{t("plugins.column.state")}</th>
          <th>{t("plugins.column.restarts")}</th>
          <th>{t("plugins.column.since")}</th>
          <th>{t("plugins.column.lastError")}</th>
          {canManage && <th>{t("plugins.column.actions")}</th>}
        </tr>
      </thead>
      <tbody>
        {plugins.map((p) => {
          const label = STATE_LABEL[p.state];
          const hintKey = STATE_HINT[p.state];
          const hint = hintKey ? t(hintKey) : "";
          return (
            <tr key={p.id}>
              <td data-label={t("plugins.column.plugin")} className="mono">
                {p.id}
              </td>
              <td data-label={t("plugins.column.version")} className="mono">
                {p.version}
              </td>
              <td data-label={t("plugins.column.state")}>
                <span
                  className={`status ${STATE_CLASS[p.state] ?? "off"}`}
                  title={hint || undefined}
                >
                  {label ? t(label) : p.state}
                </span>
              </td>
              <td data-label={t("plugins.column.restarts")}>{p.restarts}</td>
              <td data-label={t("plugins.column.since")}>
                {p.since ? formatAgo(p.since, undefined, t) : "–"}
              </td>
              <td data-label={t("plugins.column.lastError")} className="wrap">
                {p.last_error || "–"}
                {p.last_error && (
                  <div className="hint">{t("plugins.ownWords")}</div>
                )}
                {hint && <div className="hint">{hint}</div>}
              </td>
              {canManage && (
                <td data-label={t("plugins.column.actions")}>
                  <button type="button" className="install-btn danger-ghost" disabled={busy} aria-label={`${t("store.remove")}: ${p.id}`} onClick={() => onAskRemove(p)}>
                    {t("store.remove")}
                  </button>
                </td>
              )}
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
