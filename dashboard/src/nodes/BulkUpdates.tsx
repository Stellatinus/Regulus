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
  type AptServer,
  type AptStatus,
  type RolloutAgent,
  type RolloutStatus,
} from "../api";
import { displayName } from "../AgentList";
import { levelLowers, versionLabel } from "../format";
import { rolloutMessageText } from "../hubTexts";
import { useT, type MessageKey } from "../i18n";
import { useConnection } from "../live";
import { useSession } from "../session";
import { Button, Field, Notice, ProgressBar, Select, Text, Row } from "../components";
import { errorMessage } from "../useApiList";
import { ApplyConfirm } from "../updates/ApplyConfirm";
import { ApplyDialog } from "../updates/ApplyDialog";
import { MESH_PHASE } from "../updates/MeshCard";
import { aptCount, runMessage, type ServerRow } from "../updates/rows";
import { IDLE_POLL_MS, LEVELS_DOC_URL, POLL_MS } from "../updates/shared";
import { WaitingServers } from "../updates/WaitingServers";

// Over 300 lines on purpose: the apt and Mesh plans, their confirm dialogs and the
// progress of the job read the state of one hook, useBulkUpdates.

// Actions on several nodes at once, from the Nodes page (#883). It does what the
// per-server cards of Settings, Mesh updates did, for the nodes ticked in the
// list, with the hub calls that exist (GET /api/updates/apt, the refresh and
// apply of apt, the rollout with `agents`): no new backend. A node that cannot
// take the action (offline, not reporting packages, connected only to be
// updated, nothing to do) is named and left out, which is not an error.

const HUB_ID = "local";

export type BulkAction = "refresh" | "security" | "all" | "mesh" | "everything";
type Reason = "offline" | "updateOnly" | "noApt" | "nothingApt" | "hub" | "current" | "cannotMesh" | "unreported" | "nothingAll" | "notTried";

interface Skip {
  id: string;
  name: string;
  reason: Reason;
  version?: string;
}

// A group action from the moment it starts until the person closes its summary.
interface Job {
  action: BulkAction;
  // The nodes the first step works on (the only one, except for "everything").
  ids: string[];
  // The nodes the Mesh step works on.
  meshIds: string[];
  wave: number;
  lowers: boolean;
  skipped: Skip[];
  names: Record<string, string>;
  phase: "apt" | "mesh" | "end";
  // started_at of the runs this job started (undefined: not started): they tie
  // the job to its runs, so an answer about an older run is not taken for them.
  aptRun?: string | null;
  meshRun?: string | null;
  notStarted: boolean;
  // Nothing could take the action: no run was started.
  nothing: boolean;
}

type Dialog =
  | { kind: "apt"; scope: "security" | "all"; everything: boolean }
  | { kind: "mesh"; everything: boolean; aptIds: string[] };

const online = (a: Agent) => a.status === "connected" && a.update_only !== true;

const rowOf = (a: Agent): ServerRow => ({
  id: a.id,
  name: displayName(a),
  online: online(a),
  version: a.version,
  isHub: a.id === HUB_ID,
  updateOnly: a.update_only === true,
  reportedAt: a.version ? (a.connected_at ?? a.last_seen_at ?? null) : null,
});

const lookup = (apt: AptStatus | null, id: string): AptServer | undefined => (Array.isArray(apt?.servers) ? apt.servers : []).find((s) => s.id === id);

// aptPlan splits the nodes ticked into those the packages action takes and
// those it leaves out, with the reason.
function aptPlan(nodes: Agent[], apt: AptStatus | null, scope: "refresh" | "security" | "all") {
  const take: Agent[] = [];
  const skip: Skip[] = [];
  for (const a of nodes) {
    const info = lookup(apt, a.id);
    const base = { id: a.id, name: displayName(a) };
    if (a.update_only) skip.push({ ...base, reason: "updateOnly" });
    else if (a.status !== "connected") skip.push({ ...base, reason: "offline" });
    else if (!info || !info.reporting || !info.supported) skip.push({ ...base, reason: "noApt" });
    else if (scope !== "refresh" && aptCount(info, scope) === 0) skip.push({ ...base, reason: "nothingApt" });
    else take.push(a);
  }
  return { take, skip };
}

// meshPlan: the nodes the hub's rollout offers an update to are its candidates.
function meshPlan(nodes: Agent[], rollout: RolloutStatus | null) {
  const take: { agent: Agent; from: RolloutAgent }[] = [];
  const skip: Skip[] = [];
  const candidates = Array.isArray(rollout?.candidates) ? rollout.candidates : [];
  for (const a of nodes) {
    const base = { id: a.id, name: displayName(a), version: a.version || "?" };
    const from = candidates.find((c) => c.id === a.id);
    if (from) take.push({ agent: a, from });
    else if (a.id === HUB_ID) skip.push({ ...base, reason: "hub" });
    else if (a.status !== "connected") skip.push({ ...base, reason: "offline" });
    // A server that has not said which version it runs is never called current (#695).
    else if (!a.version) skip.push({ ...base, reason: "unreported" });
    else if (rollout && a.version === rollout.target) skip.push({ ...base, reason: "current" });
    else skip.push({ ...base, reason: "cannotMesh" });
  }
  return { take, skip };
}

// Progress of one node while a run works on it, or after it, until the summary is closed.
export interface NodeProgress {
  label: string;
  text: string;
  percent?: number;
  tone: "mesh" | "apt" | "failed";
  message?: string;
}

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

  // "Update all" goes on from one step to the next when an answer of the hub
  // says the packages run ended; the function that does it is kept in a ref so
  // the polling below always calls the latest one.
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
        // A hub without the endpoint answers 404: no packages actions.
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

  // "Update all": the packages first and, only when that run ended well, Mesh,
  // which restarts the agent and would cut an apt run short.
  const handled = useRef<string | null>(null);
  const advance = (a: AptStatus, job: Job | null) => {
    if (!job || job.action !== "everything" || job.phase !== "apt" || job.aptRun === undefined) return;
    const run = a.run;
    if (!run || run.started_at !== job.aptRun || run.state === "running") return;
    const key = `${job.aptRun}/${run.state}`;
    if (handled.current === key) return;
    handled.current = key;
    if (run.state === "done" && job.meshIds.length > 0) void startMesh(job);
    else setJob({ ...job, phase: "end", notStarted: job.meshIds.length > 0 });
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
      if (aptPlan(nodes, apt, action).take.length === 0) return nothing(aptPlan(nodes, apt, action).skip, action);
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

  // The nodes neither step takes, with the reason that fits: offline and
  // update-only say it as it is; the rest has nothing to update.
  const everythingSkips = (aptSkip: Skip[], meshSkip: Skip[]): Skip[] =>
    aptSkip
      .filter((s) => meshSkip.some((m) => m.id === s.id))
      .map((s) => (s.reason === "offline" || s.reason === "updateOnly" ? s : { ...s, reason: "nothingAll" as Reason }));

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

  // The state of the run this job started, from the last answers of the hub.
  const tiedApt: AptRun | null = job && job.aptRun !== undefined && apt?.run && apt.run.started_at === job.aptRun ? apt.run : null;
  const tiedMesh: RolloutStatus | null = job && job.meshRun !== undefined && rollout && rollout.started_at === job.meshRun ? rollout : null;

  const progressOf = (id: string): NodeProgress | null => {
    const label = t("bulk.progress", { name: nameOf(id) });
    const meshAgents = meshRunning ? rollout.agents : tiedMesh?.agents;
    const meshMine = (Array.isArray(meshAgents) ? meshAgents : []).find((a) => a.id === id);
    if (meshMine && MESH_PHASE[meshMine.status] !== undefined) {
      const failed = meshMine.status === "failed";
      return {
        label,
        text: t(`updates.agent.${meshMine.status}` as MessageKey),
        percent: MESH_PHASE[meshMine.status],
        tone: failed ? "failed" : "mesh",
        message: failed ? rolloutMessageText(t, meshMine) : undefined,
      };
    }
    const aptRun = aptRunning ? apt.run : tiedApt;
    const aptMine = aptRun?.servers.find((s) => s.id === id);
    if (!aptMine) return null;
    const message = runMessage(t, aptMine);
    const text = t(`updates.apt.status.${aptMine.status}` as MessageKey);
    if (aptMine.status === "failed") return { label, text, percent: 100, tone: "failed", message };
    if (aptMine.status === "done") return { label, text, percent: 100, tone: "apt" };
    if (aptMine.status === "skipped") return { label, text, tone: "apt", message };
    // While the server works, the package it is on and how far it is (#871).
    const live = aptMine.status === "running" ? aptMine.progress : undefined;
    if (live?.current) {
      const percent = live.total > 0 ? Math.round((live.done.length / live.total) * 100) : undefined;
      return { label, text: t("updates.apt.run.nowShort", { name: live.current }), percent, tone: "apt" };
    }
    return { label, text, tone: "apt" };
  };

  const finished = (() => {
    if (!job) return false;
    if (job.nothing || job.phase === "end") return true;
    if (job.phase === "mesh") return tiedMesh !== null && tiedMesh.state !== "running";
    // "Update all" goes on to Mesh, or ends, by the effect above.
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

// MeshConfirm is the one confirmation of a Mesh update of a group (#693): the
// nodes and the version each runs, the tick to move to a less stable level
// (asked once for the group, #487) and how many to update at a time. It is the
// ApplyConfirm dialog every update uses.
function MeshConfirm({
  plan,
  rollout,
  then,
  busy,
  onCancel,
  onStart,
}: {
  plan: ReturnType<typeof meshPlan>;
  rollout: RolloutStatus | null;
  then: boolean;
  busy: boolean;
  onCancel: () => void;
  onStart: (wave: number, lowers: boolean) => void;
}) {
  const t = useT();
  const [wave, setWave] = useState(1);
  const target = rollout?.target ?? "";
  const targetLevel = rollout?.target_level ?? "stable";
  const lowering = plan.take.filter((x) => x.from.lowers_level ?? (rollout ? levelLowers(x.from.from, rollout.target) : false));
  const lowerFrom = [...new Set(lowering.map((x) => versionLabel(x.from.from)))].join(", ");
  const toLevelName = t(`updates.channel.${targetLevel}` as MessageKey);
  const waiting = rollout?.waiting ?? [];
  const n = plan.take.length;
  return (
    <ApplyConfirm
      title={t("updates.rollout.confirmTitle", { target })}
      text={
        <>
          {t(n === 1 ? "updates.rollout.confirmOne" : "updates.rollout.confirmMany", { count: n, target, wave })}
          {then ? ` ${t("bulk.mesh.then")}` : ""}
        </>
      }
      lowerLabel={
        lowering.length > 0 ? (
          <>
            {t("updates.lower.serversConfirm")} ({lowerFrom} → {versionLabel(target)}){" "}
            <a href={LEVELS_DOC_URL} target="_blank" rel="noreferrer">
              {t("updates.lower.levelsLink")}
            </a>
          </>
        ) : undefined
      }
      busy={busy}
      onConfirm={(lowerOk) => onStart(wave, lowering.length > 0 && lowerOk)}
      onCancel={onCancel}
    >
      <ul aria-label={t("updates.rollout.behindLabel")}>
        {plan.take.map((x) => (
          <li key={x.agent.id}>{t("updates.rollout.runs", { name: displayName(x.agent), version: x.from.from })}</li>
        ))}
      </ul>
      {plan.skip.length > 0 && <Text as="p" tone="muted">{t("bulk.mesh.skipped", { count: plan.skip.length })}</Text>}
      {waiting.length > 0 && <WaitingServers waiting={waiting} />}
      {lowering.length > 0 && (
        <Notice kind="warn" look="note" role="alert" as="div" aria-label={t("updates.lower.label")}>
          <p>
            <strong>
              {t(lowering.length === 1 ? "updates.lower.serversOne" : "updates.lower.serversMany", { count: lowering.length, toLevel: toLevelName, versions: lowerFrom })}
            </strong>
          </p>
          <p>{t("updates.lower.serversMeaning", { toLevel: toLevelName })}</p>
        </Notice>
      )}
      {n > 1 && (
        <Field label={t("updates.rollout.atATime")}>
          <Select
            value={wave}
            onChange={(e) => setWave(Number(e.target.value))}
            options={[
              { value: 1, label: "1" },
              { value: 3, label: "3" },
              { value: 10, label: "10" },
              { value: 100, label: t("updates.rollout.all") },
            ]}
          />
        </Field>
      )}
    </ApplyConfirm>
  );
}

const ACTION_LABEL: Record<BulkAction, MessageKey> = {
  refresh: "bulk.refresh",
  security: "bulk.upgradeSecurity",
  all: "bulk.upgradeAll",
  mesh: "bulk.mesh",
  everything: "bulk.updateAll",
};

// BulkActions are the buttons of the bar. Packages actions are left out on a
// hub that does not have the packages endpoint (an older one).
export function BulkActions({ bulk }: { bulk: Bulk }) {
  const t = useT();
  const off = bulk.working;
  const aptOff = off || !bulk.aptReady;
  // The hub is updated first, then the servers (#823): the hub refuses a rollout
  // meanwhile, so the two buttons that start one say why they are off.
  const hubFirst = bulk.rollout?.hub_updating === true;
  return (
    <>
      {!bulk.aptMissing && (
        <>
          <Button variant="action" disabled={aptOff} onClick={() => bulk.ask("refresh")}>
            {t("bulk.refresh")}
          </Button>
          <Button variant="action" disabled={aptOff} onClick={() => bulk.ask("all")}>
            {t("bulk.upgradeAll")}
          </Button>
          <Button variant="action" disabled={aptOff} onClick={() => bulk.ask("security")}>
            {t("bulk.upgradeSecurity")}
          </Button>
        </>
      )}
      <Button variant="action" disabled={off || bulk.rollout === null || hubFirst} title={hubFirst ? t("bulk.hubFirst") : undefined} onClick={() => bulk.ask("mesh")}>
        {t("bulk.mesh")}
      </Button>
      {!bulk.aptMissing && (
        <Button variant="action" disabled={aptOff || bulk.rollout === null || hubFirst} title={hubFirst ? t("bulk.hubFirst") : t("bulk.updateAllHint")} onClick={() => bulk.ask("everything")}>
          {t("bulk.updateAll")}
        </Button>
      )}
      {hubFirst && (
        <Text tone="muted" role="status">
          {t("bulk.hubFirst")}
        </Text>
      )}
    </>
  );
}

// BulkStatus is what a group action says while it works and after it: a line
// with its state, a stop while it runs, and when it ends the summary: how many
// nodes are done, which failed and why, and which were skipped and why.
export function BulkStatus({ bulk }: { bulk: Bulk }) {
  const t = useT();
  const { job } = bulk;
  if (!job && !bulk.error && !bulk.running) return null;
  const reason = (s: Skip) => t(`bulk.reason.${s.reason}` as MessageKey, { version: s.version ?? "" });
  const results = job && bulk.finished ? resultsOf(job, bulk, t) : null;
  const skipped = job ? [...job.skipped, ...(results?.notTried ?? [])] : [];
  const taken = job ? new Set([...job.ids, ...job.meshIds]).size : 0;
  const failed = results?.failed ?? [];
  const state = bulk.finished ? finalState(job, bulk) : "running";
  return (
    <div className="bulk-status" role="group" aria-label={t("bulk.status")}>
      {bulk.error && <Notice kind="error">{bulk.error}</Notice>}
      {job && (
        <>
          <Notice kind={failed.length > 0 || state === "failed" ? "error" : "success"}>
            <strong>{t(ACTION_LABEL[job.action])}</strong>: {job.nothing ? t("bulk.nothing") : state === "running" ? t("bulk.running") : t(`updates.apt.run.${state}` as MessageKey)}
          </Notice>
          {bulk.finished && !job.nothing && (
            <p>{t("bulk.summary", { ok: results?.ok ?? 0, total: taken + job.skipped.length, failed: failed.length, skipped: skipped.length })}</p>
          )}
          {job.notStarted && <Notice kind="error">{t("bulk.notStarted")}</Notice>}
          {bulk.finished && failed.length > 0 && (
            <ul aria-label={t("bulk.failedLabel")}>
              {failed.map((f) => (
                <li key={f.id}>{f.message ? t("bulk.failedRow", { name: f.name, message: f.message }) : t("bulk.failedRowNoMessage", { name: f.name })}</li>
              ))}
            </ul>
          )}
          {skipped.length > 0 && (
            <>
              <Text as="p" tone="muted">{t("bulk.skippedIntro", { count: skipped.length })}</Text>
              <ul aria-label={t("bulk.skippedLabel")}>
                {skipped.map((s) => (
                  <li key={s.id}>{t("bulk.skippedRow", { name: s.name, reason: reason(s) })}</li>
                ))}
              </ul>
            </>
          )}
        </>
      )}
      <Row actions as="p">
        {bulk.running && (
          <Button disabled={bulk.busy} onClick={bulk.stop}>
            {t("bulk.stop")}
          </Button>
        )}
        {bulk.finished && <Button onClick={bulk.dismiss}>{t("bulk.dismiss")}</Button>}
      </Row>
    </div>
  );
}

type Tr = ReturnType<typeof useT>;

// What each node ended with, from the runs this job started: done when every
// step it was given ended well, failed when one did, not tried otherwise (the
// run was stopped before it).
function resultsOf(job: Job, bulk: Bulk, t: Tr) {
  const failed: { id: string; name: string; message: string }[] = [];
  const notTried: Skip[] = [];
  let ok = 0;
  for (const id of new Set([...job.ids, ...job.meshIds])) {
    const name = job.names[id] ?? id;
    const a = job.ids.includes(id) ? bulk.tiedApt?.servers.find((s) => s.id === id) : undefined;
    const m = job.meshIds.includes(id) ? bulk.tiedMesh?.agents.find((s) => s.id === id) : undefined;
    if (a?.status === "failed") failed.push({ id, name, message: runMessage(t, a) ?? "" });
    else if (m?.status === "failed") failed.push({ id, name, message: rolloutMessageText(t, m) ?? "" });
    else if ((!job.ids.includes(id) || a?.status === "done") && (!job.meshIds.includes(id) || m?.status === "updated")) ok++;
    else notTried.push({ id, name, reason: "notTried" });
  }
  return { ok, failed, notTried };
}

const finalState = (job: Job | null, bulk: Bulk): "done" | "failed" | "stopped" => {
  const states = [bulk.tiedApt?.state, bulk.tiedMesh?.state].filter((s) => s && s !== "running" && s !== "idle");
  if (states.includes("failed") || (job?.notStarted && !states.includes("stopped"))) return "failed";
  return states.includes("stopped") ? "stopped" : "done";
};

// NodeProgressBar is the bar under a node of the list while a run works on it.
export function NodeProgressBar({ progress }: { progress: NodeProgress }) {
  return <ProgressBar label={progress.label} text={progress.text} percent={progress.percent} tone={progress.tone} message={progress.message} />;
}
