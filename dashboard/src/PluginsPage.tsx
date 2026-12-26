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
import { formatAgo, formatBytes } from "./format";
import { useT, type MessageKey } from "./i18n";
import { usePluginsVersion } from "./live";
import { useSession } from "./session";
import { stepText, storeErrorText, STORE_INSTALL_PERMISSION } from "./store";
import { Button, Card, Dialog, DialogActions, Hint, Notice, PageHeader, StatusBadge, type StatusState, Text } from "./components";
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

// The badge colour of a state (components/StatusBadge.css .status.*).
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

  const plugins = state.kind === "ready" && state.data.hub.enabled && !state.data.hub.problem ? state.data.hub.plugins : undefined;
  // A title with a count over one card per plugin, like Apps (#902, #794): no
  // panel around it.
  return (
    <section aria-labelledby="plugins-heading">
      <PageHeader level={2} id="plugins-heading" title={t("plugins.title")} count={plugins && plugins.length > 0 ? plugins.length : undefined} />
      {state.kind === "loading" && <p>{t("plugins.loading")}</p>}
      {state.kind === "error" && (
        <Notice kind="error">{t("plugins.loadError", { message: state.message })}</Notice>
      )}
      {state.kind === "ready" &&
        (!state.data.hub.enabled ? (
          <p>{t("plugins.hub.off")}</p>
        ) : state.data.hub.problem ? (
          <Notice kind="error" box as="p" role="none">
            {t("plugins.hub.problem", { problem: state.data.hub.problem })}
          </Notice>
        ) : state.data.hub.plugins.length === 0 ? (
          <p>
            {t("plugins.hub.none")}{" "}
            <a href="#/plugins/store">{t("plugins.hub.openStore")}</a>
          </p>
        ) : (
          <PluginCards plugins={state.data.hub.plugins} canManage={can(session?.user, STORE_INSTALL_PERMISSION)} onRemoved={() => setReload((n) => n + 1)} />
        ))}
    </section>
  );
}

// A removal asks first (a second step, never one click), then makes the same
// call as Remove in the Store (#573) and shows the same steps (#530). The hub
// decides whether it is allowed: a refusal is shown as it is and nothing
// changes (#596).
function PluginCards({ plugins, canManage, onRemoved }: { plugins: PluginStatus[]; canManage: boolean; onRemoved: () => void }) {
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
          <Text as="p" tone="muted">{t("store.working.remove", { name: removing })}</Text>
          <Text as="p" tone="muted">{stepText(t, progress)}</Text>
        </div>
      )}
      {notice && (
        <Notice kind={notice.kind === "error" ? "error" : "info"} box={notice.kind === "error"} look={notice.kind === "error" ? undefined : "muted"} as="p">
          {notice.text}
        </Notice>
      )}
      <PluginGrid plugins={plugins} canManage={canManage} busy={removing !== null} onAskRemove={setAsking} />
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
          <Text as="p" tone="muted">{t("plugins.remove.refusal")}</Text>
        </Dialog>
      )}
    </>
  );
}

function PluginGrid({ plugins, canManage, busy, onAskRemove }: { plugins: PluginStatus[]; canManage: boolean; busy: boolean; onAskRemove: (p: PluginStatus) => void }) {
  const t = useT();
  return (
    <div className="apps-grid">
      {plugins.map((p) => {
        const label = STATE_LABEL[p.state];
        const hintKey = STATE_HINT[p.state];
        const hint = hintKey ? t(hintKey) : "";
        return (
          <Card key={p.id} as="section" headingId={`plugin-${p.id}`} title={<Text mono>{p.id}</Text>}>
            <Text as="div" tone="muted" mono>{t("plugins.column.version")}: {p.version || "–"}</Text>
            <StatusBadge state={STATE_CLASS[p.state] ?? "off"} title={hint || undefined}>
              {label ? t(label) : p.state}
            </StatusBadge>
            <Text as="div" tone="muted">
              {t("plugins.column.restarts")}: {p.restarts}
              {" · "}
              {t("plugins.column.since")}: {p.since ? formatAgo(p.since, undefined, t) : "–"}
            </Text>
            {/* A plugin that is only a page ("loaded") has no process to measure. */}
            <Text as="div" tone="muted">
              {t("plugins.column.memory")}: {p.state === "loaded" ? t("plugins.memory.noProcess") : p.memory_bytes ? formatBytes(p.memory_bytes) : t("plugins.memory.unknown")}
            </Text>
            {p.last_error && (
              <>
                <div className="wrap">
                  <Text tone="muted">{t("plugins.column.lastError")}: </Text>
                  <span>{p.last_error}</span>
                </div>
                <Hint>{t("plugins.ownWords")}</Hint>
              </>
            )}
            {hint && <Hint>{hint}</Hint>}
            {canManage && (
              <DialogActions>
                <Button className="install-btn danger-ghost" disabled={busy} aria-label={`${t("store.remove")}: ${p.id}`} onClick={() => onAskRemove(p)}>
                  {t("store.remove")}
                </Button>
              </DialogActions>
            )}
          </Card>
        );
      })}
    </div>
  );
}
