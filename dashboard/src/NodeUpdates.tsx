import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ApiError,
  applyApt,
  applyUpdate,
  can,
  checkForUpdates,
  checkOsRelease,
  downloadUpdate,
  fetchApt,
  fetchRollout,
  fetchUpdates,
  refreshApt,
  startRollout,
  stopApt,
  type Agent,
  type AptPackage,
  type AptScope,
  type AptStatus,
  type RolloutStatus,
  type UpdateStatus,
} from "./api";
import { Button, Notice } from "./components";
import { useT } from "./i18n";
import { useConnection } from "./live";
import { useSession } from "./session";
import { ApplyDialog } from "./updates/ApplyDialog";
import { AptSteps } from "./updates/AptSteps";
import { nodeRowOf, NodeUpdatesReadOnly, useFreshAgent } from "./updates/NodeUpdatesReadOnly";
import { SystemCard, type ReleaseCheckState } from "./updates/SystemCard";
import { UnitsAlerts } from "./updates/UnitsAlerts";
import { UnitsCard } from "./updates/UnitsCard";
import { AptCard } from "./updates/AptCard";
import { MeshCard } from "./updates/MeshCard";
import { errorMessage } from "./useApiList";

const POLL_MS = 2000;
const IDLE_POLL_MS = 5000;
const HUB_ID = "local";

export function NodeUpdates({ agent, online }: { agent: Agent; online: boolean }) {
  const session = useSession();
  return can(session?.user, "core.update") ? <Full agent={agent} online={online} /> : <NodeUpdatesReadOnly agent={agent} online={online} />;
}

function Full({ agent, online }: { agent: Agent; online: boolean }) {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const connection = useConnection();
  const row = useMemo(() => nodeRowOf(agent, online), [agent, online]);
  const [status, setStatus] = useState<UpdateStatus | null>(null);
  const [rollout, setRollout] = useState<RolloutStatus | null>(null);
  const [apt, setApt] = useState<AptStatus | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
    const [confirm, setConfirm] = useState<AptScope | null>(null);
  // The packages ticked in the apt card, for the scope "selected" (#711).
  const [selection, setSelection] = useState<Record<string, string[]>>({});
  // The units of a remote agent (#643, #707, #791): not the hub's own server,
  // which has its installation check, and not a server that is off.
  const showUnits = online && agent.id !== HUB_ID && agent.role !== "hub";
  const [repairAsked, setRepairAsked] = useState(false);
  const [unitsAgent, refreshUnits] = useFreshAgent(agent, showUnits, repairAsked || agent.units?.repair?.state === "queued");
  // The packages the node had when the last apply started, to say afterwards
  // which are done and which stayed.
  const [before, setBefore] = useState<AptPackage[] | null>(null);
  // The answer of the check for a newer release of the distribution (#911),
  // for the node the window shows.
  const [osRelease, setOsRelease] = useState<ReleaseCheckState>({ state: "idle" });

  const fail = useCallback(
    (err: unknown) => {
      if (err instanceof ApiError && err.status === 401) expired?.();
      else setError(errorMessage(err));
    },
    [expired],
  );

  const aptRunning = apt?.run?.state === "running";
  const meshRunning = rollout?.state === "running";
  const releaseWorking = status?.checking === true || status?.downloading === true || status?.applying === true;
  // "Update all": when the apt run it waited for has ended well, Mesh starts.
  const thenMeshRef = useRef(false);
  const wasRunning = useRef(false);
  const meshRunRef = useRef<(lowerOk?: boolean) => Promise<void>>(() => Promise.resolve());
  const load = useCallback((signal: AbortSignal) => {
    fetchUpdates(signal).then(setStatus, () => undefined);
    fetchRollout(signal).then(setRollout, () => undefined);
    fetchApt(signal).then((a) => {
      setApt(a);
      const running = a.run?.state === "running";
      if (thenMeshRef.current && wasRunning.current && !running) {
        thenMeshRef.current = false;
        if (a.run?.state === "done") void meshRunRef.current();
      }
      wasRunning.current = running;
    }, () => undefined);
  }, []);
  useEffect(() => {
    const controller = new AbortController();
    load(controller.signal);
    return () => controller.abort();
  }, [load, connection]);
  useEffect(() => {
    const controller = new AbortController();
    const timer = window.setInterval(() => load(controller.signal), aptRunning || meshRunning || releaseWorking ? POLL_MS : IDLE_POLL_MS);
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [load, aptRunning, meshRunning, releaseWorking]);

  const info = (Array.isArray(apt?.servers) ? apt.servers : []).find((s) => s.id === agent.id);
  const ready = info && info.reporting && info.supported ? info : null;
  const mineApt = (apt?.run?.servers ?? []).find((s) => s.id === agent.id);
  const cand = (Array.isArray(rollout?.candidates) ? rollout.candidates : []).find((c) => c.id === agent.id);

  const run = async (action: () => Promise<AptStatus>) => {
    setError("");
    setBusy(true);
    try {
      setApt(await action());
    } catch (err) {
      fail(err);
    } finally {
      setBusy(false);
    }
  };
  // lowerOk is the yes given in the Mesh card's dialog to a move to a less
  // stable level; the step chained after "Update all" never has it (#693).
  const meshRun = async (lowerOk = false) => {
    setError("");
    setBusy(true);
    try {
      setRollout(await startRollout(1, cand?.lowers_level === true && lowerOk, [agent.id]));
    } catch (err) {
      fail(err);
    } finally {
      setBusy(false);
    }
  };

  // The hub's release: look for it, download it, install it (the hub does it).
  const release = async (action: () => Promise<UpdateStatus>) => {
    setError("");
    setBusy(true);
    try {
      setStatus(await action());
    } catch (err) {
      fail(err);
      fetchUpdates().then(setStatus, () => undefined);
    } finally {
      setBusy(false);
    }
  };

  // "Download and install" (#912): the hub downloads in the background, so the
  // install starts when the release is staged, not before. The yes to a less
  // stable level was asked once, in the confirmation of the button.
  const installPending = useRef<boolean | null>(null);
  useEffect(() => {
    const lower = installPending.current;
    if (lower === null || status === null) return;
    const want = status.latest?.version;
    if (status.download_error || !want) {
      installPending.current = null;
      return;
    }
    if (status.staged !== null && status.staged.version === want && !status.applying) {
      installPending.current = null;
      void release(() => applyUpdate(lower));
    }
  });
  const downloadAndInstall = (lower: boolean) => {
    installPending.current = lower;
    void release(downloadUpdate);
  };
  // The node window's one Check now: on the hub it looks for a release, and on
  // another node it reads the hub's state again (a node has no release of its
  // own to look for; it follows the hub).
  const check = () => {
    if (row.isHub) {
      void release(checkForUpdates);
      return;
    }
    setError("");
    setBusy(true);
    void Promise.all([
      fetchUpdates().then(setStatus, () => undefined),
      fetchRollout().then(setRollout, () => undefined),
      fetchApt().then(setApt, () => undefined),
    ]).finally(() => setBusy(false));
  };

  useEffect(() => {
    meshRunRef.current = meshRun;
  });

  // "Check updates" of the operating system card: the node's package lists are
  // read again (what says whether the system has updates), and, when the agent
  // can, the node is asked whether the distribution has a newer release. Both
  // only read; nothing is installed.
  const systemCheck = () => {
    void run(() => refreshApt([agent.id]));
    if (agent.os_release?.supported !== true) return;
    setOsRelease({ state: "checking" });
    checkOsRelease(agent.id).then(
      (result) => setOsRelease({ state: "done", result }),
      (err: unknown) => {
        if (err instanceof ApiError && err.status === 401) expired?.();
        setOsRelease({ state: "error", message: errorMessage(err) });
      },
    );
  };

  const pending = (ready && ready.upgradable > 0 ? 1 : 0) + (cand ? 1 : 0);
  const working = aptRunning || meshRunning || busy;
  const startApply = (scope: Exclude<AptScope, "selected">) => setConfirm(scope);

  if (status === null) {
    return (
      <div>
        <div className="ws-section-head">
          <span className="ws-section-title">{t("nodes.updates.title")}</span>
        </div>
      </div>
    );
  }
  return (
    <div>
      <div className="ws-section-head">
        <span className="ws-section-title">{t("nodes.updates.title")}</span>
        {pending > 1 && online && (
          <Button
            variant="action"
            disabled={working}
            onClick={() => {
              // A move to a less stable level needs its own yes, in the Mesh card.
              thenMeshRef.current = cand?.lowers_level !== true;
              startApply("all");
            }}
          >
            {t("nodes.updates.all")}
          </Button>
        )}
      </div>
      {!online && <Notice kind="warn" box>{t("nodes.updates.offline")}</Notice>}
      {error && <Notice kind="error">{error}</Notice>}
      <div className="updates-stack">
        {/* #913: nothing can be sent to a node that is offline, so its packages
            and its operating system are not drawn at all. */}
        {online && (
          <>
            <AptCard
              row={row}
              info={info}
              run={apt?.run ?? null}
              busy={working}
              onRefresh={() => void run(() => refreshApt([agent.id]))}
              onUpgrade={startApply}
              onUpgradeSelected={(names) => {
                setSelection({ [agent.id]: names });
                setConfirm("selected");
              }}
            />
            {before && mineApt && (
              <AptSteps
                packages={before}
                remaining={ready?.packages ?? []}
                progress={mineApt.progress}
                run={apt?.run ?? null}
                agentId={agent.id}
                onStop={() => void run(stopApt)}
                busy={busy}
              />
            )}
            <SystemCard
              agent={agent}
              info={info}
              run={apt?.run ?? null}
              busy={busy || osRelease.state === "checking"}
              release={osRelease}
              onCheck={systemCheck}
            />
          </>
        )}
        <MeshCard
          row={row}
          status={status}
          rollout={rollout}
          busy={working}
          onUpdate={(lowers) => void meshRun(lowers)}
          onCheck={check}
          onDownloadUpdate={() => void release(downloadUpdate)}
          onInstallUpdate={(lower) => void release(() => applyUpdate(lower))}
          onDownloadAndInstall={downloadAndInstall}
        />
        <UnitsAlerts subject={agent.id === HUB_ID || agent.role === "hub" ? "hub:units" : `agent:${agent.id}:units`} />
        {showUnits && (
          <UnitsCard
            agent={unitsAgent}
            canRepair
            onRequested={() => {
              setRepairAsked(true);
              refreshUnits();
            }}
          />
        )}
      </div>
      {confirm && apt && (
        <ApplyDialog
          scope={confirm}
          selection={selection}
          rows={[row]}
          maintenance={apt.window}
          aptOf={(id) => (id === agent.id ? info : undefined)}
          busy={busy}
          onCancel={() => {
            setConfirm(null);
            thenMeshRef.current = false;
          }}
          onApply={(ids) => {
            const scope = confirm;
            setConfirm(null);
            const chosen = new Set(selection[agent.id] ?? []);
            setBefore(
              (info?.packages ?? []).filter((p) =>
                scope === "selected" ? chosen.has(p.name) : scope === "all" || p.security,
              ),
            );
            void run(() => applyApt(ids, scope, true, scope === "selected" ? selection : undefined));
          }}
        />
      )}
    </div>
  );
}
