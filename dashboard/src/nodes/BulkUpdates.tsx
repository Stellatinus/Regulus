import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import {
  ApiError,
  applyApt,
  fetchApt,
  fetchRollout,
  refreshApt,
  startRollout,
  stopApt,
  stopRollout,
  type Agent,
  type AptRun,
  type AptStatus,
  type RolloutStatus,
} from "../api";
import { displayName } from "../AgentList";
import { useT } from "../i18n";
import { useConnection } from "../live";
import { useSession } from "../session";
import { errorMessage } from "../useApiList";
import { ApplyDialog } from "../updates/ApplyDialog";
import { IDLE_POLL_MS, POLL_MS } from "../updates/shared";
import {
  aptPlan,
  computeNodeProgress,
  everythingSkips,
  lookup,
  meshPlan,
  rowOf,
  type BulkAction,
  type Dialog,
  type Job,
  type NodeProgress,
  type Skip,
} from "./bulkPlan";
import { MeshConfirm } from "./MeshConfirm";

export type { BulkAction, NodeProgress } from "./bulkPlan";
export { BulkActions, BulkStatus, NodeProgressBar } from "./BulkStatus";

export function useBulkUpdates({ agents, enabled, selected, clear }: { agents: Agent[]; enabled: boolean; selected: Set<string>; clear: () => void }) {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const connection = useConnection();
  const [apt, setApt] = useState<AptStatus | null>(null);
  const [aptMissing, setAptMissing] = useState(false);
  const [rollout, setRollout] = useState<RolloutStatus | null>(null);
  const [job, setJob] = useState<Job | null>(null);
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const fail = useCallback(
    (err: unknown) => {
      if (err instanceof ApiError && err.status === 401) expired?.();
      else setError(errorMessage(err));
    },
    [expired],
  );

  const aptRunning = apt?.run?.state === "running";
  const meshRunning = rollout?.state === "running";
  const active = selected.size > 0 || job !== null || aptRunning || meshRunning;

  const jobRef = useRef<Job | null>(null);
  const advanceRef = useRef<(a: AptStatus, j: Job | null) => void>(() => undefined);
  const load = useCallback((signal: AbortSignal) => {
    fetchApt(signal).then(
      (a) => {
        setApt(a);
        advanceRef.current(a, jobRef.current);
        setAptMissing(false);
      },
      (err: unknown) => {
        if (!signal.aborted && err instanceof ApiError && err.status === 404) setAptMissing(true);
      },
    );
    fetchRollout(signal).then(setRollout, () => undefined);
  }, []);
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    load(controller.signal);
    return () => controller.abort();
  }, [enabled, load, connection]);
  useEffect(() => {
    if (!enabled || !active) return;
    const controller = new AbortController();
    const timer = window.setInterval(() => load(controller.signal), aptRunning || meshRunning ? POLL_MS : IDLE_POLL_MS);
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [enabled, active, aptRunning, meshRunning, load]);

  const nodes = agents.filter((a) => selected.has(a.id));
  const nameOf = (id: string) => job?.names[id] ?? displayName(agents.find((a) => a.id === id) ?? ({ id } as Agent));

  const begin = (action: BulkAction, ids: string[], meshIds: string[], skipped: Skip[], wave = 1, lowers = false): Job => ({
    action,
    ids,
    meshIds,
    wave,
    lowers,
    skipped,
    names: Object.fromEntries(nodes.map((a) => [a.id, displayName(a)])),
    phase: action === "mesh" ? "mesh" : "apt",
    notStarted: false,
    nothing: false,
  });

  const startMesh = async (j: Job) => {
    setError("");
    setBusy(true);
    try {
      const r = await startRollout(j.wave, j.lowers, j.meshIds);
      setRollout(r);
      setJob({ ...j, phase: "mesh", meshRun: r.started_at });
    } catch (err) {
      fail(err);
      setJob(null);
    } finally {
      setBusy(false);
    }
  };

  const startApt = async (j: Job, scope: "refresh" | "security" | "all") => {
    setError("");
    setBusy(true);
    try {
      const a = scope === "refresh" ? await refreshApt(j.ids) : await applyApt(j.ids, scope, true);
      setApt(a);
      const next: Job = { ...j, phase: "apt", aptRun: a.run?.started_at ?? null };
      setJob(next);
      advanceRef.current(a, next);
    } catch (err) {
      fail(err);
      setJob(null);
    } finally {
      setBusy(false);
    }
  };

  const handled = useRef<string | null>(null);
  const advance = (a: AptStatus, curJob: Job | null) => {
    if (!curJob || curJob.action !== "everything" || curJob.phase !== "apt" || curJob.aptRun === undefined) return;
    const run = a.run;
    if (!run || run.started_at !== curJob.aptRun || run.state === "running") return;
    const key = `${curJob.aptRun}/${run.state}`;
    if (handled.current === key) return;
    handled.current = key;
    if (run.state === "done" && curJob.meshIds.length > 0) void startMesh(curJob);
    else setJob({ ...curJob, phase: "end", notStarted: curJob.meshIds.length > 0 });
  };
  useEffect(() => {
    jobRef.current = job;
    advanceRef.current = advance;
  });

  const nothing = (skipped: Skip[], action: BulkAction) => {
    setJob({ ...begin(action, [], [], skipped), phase: "end", nothing: true });
    clear();
  };

  const ask = (action: BulkAction) => {
    setError("");
    if (action === "refresh") {
      const { take, skip } = aptPlan(nodes, apt, "refresh");
      if (take.length === 0) return nothing(skip, action);
      const j = begin(action, take.map((a) => a.id), [], skip);
      clear();
      void startApt(j, "refresh");
    } else if (action === "security" || action === "all") {
      const plan = aptPlan(nodes, apt, action);
      if (plan.take.length === 0) return nothing(plan.skip, action);
      setDialog({ kind: "apt", scope: action, everything: false });
    } else if (action === "mesh") {
      const { take, skip } = meshPlan(nodes, rollout);
      if (take.length === 0) return nothing(skip, action);
      setDialog({ kind: "mesh", everything: false, aptIds: [] });
    } else {
      const a = aptPlan(nodes, apt, "all");
      const m = meshPlan(nodes, rollout);
      if (a.take.length === 0 && m.take.length === 0) return nothing(everythingSkips(a.skip, m.skip), action);
      setDialog(a.take.length > 0 ? { kind: "apt", scope: "all", everything: true } : { kind: "mesh", everything: true, aptIds: [] });
    }
  };

  const stop = async () => {
    setError("");
    setBusy(true);
    try {
      if (meshRunning) setRollout(await stopRollout());
      else setApt(await stopApt());
    } catch (err) {
      fail(err);
    } finally {
      setBusy(false);
    }
  };

  const tiedApt: AptRun | null = job && job.aptRun !== undefined && apt?.run && apt.run.started_at === job.aptRun ? apt.run : null;
  const tiedMesh: RolloutStatus | null = job && job.meshRun !== undefined && rollout && rollout.started_at === job.meshRun ? rollout : null;

  const progressOf = (id: string): NodeProgress | null =>
    computeNodeProgress({ id, name: nameOf(id), t, meshRunning, rollout, tiedMesh, aptRunning, apt, tiedApt });

  const finished = (() => {
    if (!job) return false;
    if (job.nothing || job.phase === "end") return true;
    if (job.phase === "mesh") return tiedMesh !== null && tiedMesh.state !== "running";
    return job.action !== "everything" && tiedApt !== null && tiedApt.state !== "running";
  })();
  const running = aptRunning || meshRunning || (job !== null && !finished);
  const working = busy || running;
  const openMesh = (aptIds: string[]) => setDialog((d) => (d && d.kind === "apt" ? { kind: "mesh", everything: true, aptIds } : d));

  const dialogs = (): ReactNode => {
    if (!dialog) return null;
    if (dialog.kind === "apt") {
      return (
        <ApplyDialog
          scope={dialog.scope}
          rows={nodes.map(rowOf)}
          maintenance={apt?.window}
          aptOf={(id) => lookup(apt, id)}
          busy={busy}
          onCancel={() => setDialog(null)}
          onApply={(ids) => {
            const plan = aptPlan(nodes, apt, dialog.scope);
            if (dialog.everything) {
              const m = meshPlan(nodes, rollout);
              if (m.take.length > 0) return openMesh(ids);
              setDialog(null);
              const j = begin("everything", ids, [], everythingSkips(plan.skip, m.skip));
              clear();
              void startApt(j, "all");
              return;
            }
            setDialog(null);
            const j = begin(dialog.scope, ids, [], plan.skip);
            clear();
            void startApt(j, dialog.scope);
          }}
        />
      );
    }
    const m = meshPlan(nodes, rollout);
    return (
      <MeshConfirm
        plan={m}
        rollout={rollout}
        then={dialog.everything && dialog.aptIds.length > 0}
        busy={busy}
        onCancel={() => setDialog(null)}
        onStart={(wave, lowers) => {
          setDialog(null);
          const ids = m.take.map((x) => x.agent.id);
          if (dialog.everything && dialog.aptIds.length > 0) {
            const a = aptPlan(nodes, apt, "all");
            const j = begin("everything", dialog.aptIds, ids, everythingSkips(a.skip, m.skip), wave, lowers);
            clear();
            void startApt(j, "all");
          } else {
            const a = aptPlan(nodes, apt, "all");
            const j = begin(dialog.everything ? "everything" : "mesh", [], ids, dialog.everything ? everythingSkips(a.skip, m.skip) : m.skip, wave, lowers);
            clear();
            void startMesh({ ...j, phase: "mesh" });
          }
        }}
      />
    );
  };

  return {
    enabled,
    aptMissing,
    aptReady: apt !== null,
    working,
    error,
    job,
    busy,
    finished,
    running,
    ask,
    stop: () => void stop(),
    dismiss: () => {
      setJob(null);
      setError("");
    },
    progressOf,
    dialogs,
    apt,
    rollout,
    tiedApt,
    tiedMesh,
  };
}

export type Bulk = ReturnType<typeof useBulkUpdates>;
