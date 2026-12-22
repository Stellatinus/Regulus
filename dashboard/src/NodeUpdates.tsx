import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ApiError,
  applyApt,
  applyUpdate,
  can,
  checkForUpdates,
  checkOsRelease,
  downloadUpdate,
  fetchAgent,
  fetchApt,
  fetchRollout,
  fetchUpdates,
  refreshApt,
  startRollout,
  stopApt,
  type Agent,
  type AptPackage,
  type AptProgress,
  type AptRun,
  type AptScope,
  type AptServer,
  type AptStatus,
  type OsReleaseCheck,
  type RolloutStatus,
  type UpdateStatus,
} from "./api";
import { needsUpdate, versionNote } from "./AgentList";
import { formatAgo } from "./format";
import { Button, Notice, StatusBadge, Text, Dot } from "./components";
import { useT } from "./i18n";
import { useConnection } from "./live";
import { useSession } from "./session";
import { ApplyDialog } from "./updates/ApplyDialog";
import { UnitsAlerts } from "./updates/UnitsAlerts";
import { UnitsCard } from "./updates/UnitsCard";
import { AptCard } from "./updates/AptCard";
import { MeshCard } from "./updates/MeshCard";
import type { ServerRow } from "./updates/rows";
import { errorMessage } from "./useApiList";

// Over 300 lines on purpose: the node's Updates part. The job, its polling and the package
// choice are one state that the apt card, its steps and its dialogs read.

const POLL_MS = 2000;
const IDLE_POLL_MS = 5000;
const HUB_ID = "local";
// A package list shown while apt works: more than this are summarised.
const LIST_SHOWN = 12;

// NodeUpdates is the "Updates hub" of the node window (design V4, "Hub
// Aggiornamenti"): the apt packages, the system, and Regulus Mesh of ONE node,
// each with its button and its progress. It does what the Updates page of
// Settings does for every server at once, for the node you are looking at:
// the same hub calls (GET /api/updates/apt, the rollout of one agent), so no
// new backend. It needs core.update; without it the node shows only its version.
export function NodeUpdates({ agent, online }: { agent: Agent; online: boolean }) {
  const session = useSession();
  return can(session?.user, "core.update") ? <Full agent={agent} online={online} /> : <ReadOnly agent={agent} online={online} />;
}

// useFreshAgent is the node as the hub says it now. The agent the window was
// given comes from the live list, which does not carry a new units report until
// the list is read again; the units card needs it as it is, and quickly after a
// repair was asked for.
function useFreshAgent(agent: Agent, enabled: boolean, fast: boolean): [Agent, () => void] {
  const [fresh, setFresh] = useState<Agent | null>(null);
  const [tick, setTick] = useState(0);
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    const read = () => fetchAgent(agent.id, controller.signal).then(setFresh, () => undefined);
    read();
    const timer = window.setInterval(read, fast ? POLL_MS : IDLE_POLL_MS);
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [agent.id, enabled, fast, tick]);
  const merged = fresh && fresh.id === agent.id ? { ...agent, units: fresh.units, os_release: fresh.os_release } : agent;
  return [merged, () => setTick((n) => n + 1)];
}

// rowOf is the node as the shared cards want it.
const rowOf = (agent: Agent, online: boolean): ServerRow => ({
  id: agent.id,
  name: agent.name || agent.hostname || agent.id,
  online,
  version: agent.version,
  isHub: agent.id === HUB_ID,
  updateOnly: agent.update_only === true,
  reportedAt: agent.version ? (agent.connected_at ?? agent.last_seen_at ?? null) : null,
});

function Full({ agent, online }: { agent: Agent; online: boolean }) {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const connection = useConnection();
  const row = useMemo(() => rowOf(agent, online), [agent, online]);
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

// AptSteps lists the packages an apply was asked to upgrade, and says for each
// whether it is done. While it works the root helper reports the package apt is
// on and the ones it has finished (#871), which the hub keeps with the run and
// this list shows as it changes: done, being installed now, waiting. An agent
// that does not report them (an older one) leaves every package "waiting" under
// one moving bar. When the run ends the packages that are no longer upgradable
// are marked updated and the ones that stayed say so.
function AptSteps({
  packages,
  remaining,
  progress,
  run,
  agentId,
  onStop,
  busy,
}: {
  packages: AptPackage[];
  remaining: AptPackage[];
  progress?: AptProgress;
  run: AptRun | null;
  agentId: string;
  onStop: () => void;
  busy: boolean;
}) {
  const t = useT();
  const mine = run?.servers.find((s) => s.id === agentId);
  const running = run?.state === "running" && (mine?.status === "running" || mine?.status === "pending");
  const finished = run?.kind === "apply" && run.state !== "running";
  const left = new Set(remaining.map((p) => p.name));
  if (packages.length === 0 || run?.kind !== "apply") return null;
  const shown = packages.slice(0, LIST_SHOWN);
  const updated = packages.filter((p) => !left.has(p.name)).length;
  const doneNow = new Set(progress?.done ?? []);
  // Live: what the helper says it has finished, and what it is on.
  const live = running && progress !== undefined;
  const total = progress?.total || packages.length;
  const percent = Math.min(100, Math.round(((progress?.done.length ?? 0) / Math.max(1, total)) * 100));
  return (
    <div className="update-card" role="group" aria-label={t("nodes.updates.steps.label")}>
      <div className="update-card-head">
        <div>
          <div className="update-title-row">
            <span className="update-title">{t("nodes.updates.steps.title")}</span>
            {finished && (
              <StatusBadge variant="pill" tone="ok">{t("nodes.updates.steps.done", { done: updated, total: packages.length })}</StatusBadge>
            )}
          </div>
          <p className="update-desc">
            {running ? t(live ? "nodes.updates.steps.workingLive" : "nodes.updates.steps.working") : t("nodes.updates.steps.result")}
          </p>
        </div>
        {running && (
          <Button variant="action" disabled={busy} onClick={onStop}>
            {t("updates.apt.stop")}
          </Button>
        )}
      </div>
      {running && (
        <div className="update-progress-box">
          <div className={live ? "progress-track" : "progress-track indeterminate"}>
            {/* The width is the computed percent. */}
            <div
              className="progress-fill"
              style={live ? { background: "var(--accent-apt)", width: `${percent}%` } : { background: "var(--accent-apt)" }}
            />
          </div>
        </div>
      )}
      {live && (
        <p className="update-desc apt-live" role="status">
          {progress?.current
            ? t("nodes.updates.steps.now", { name: progress.current, done: progress.done.length, total })
            : t("nodes.updates.steps.between", { done: progress?.done.length ?? 0, total })}
        </p>
      )}
      <ul className="apt-steps">
        {shown.map((p) => {
          const state = running
            ? live && doneNow.has(p.name)
              ? "updated"
              : live && progress?.current === p.name
                ? "current"
                : "waiting"
            : left.has(p.name)
              ? "stayed"
              : "updated";
          return (
            <li key={p.name} className={`apt-step ${state}`}>
              <Text mono>{p.name}</Text>
              <Text tone="muted" mono>
                {p.old_version} → {p.new_version}
              </Text>
              <span className="apt-step-state">{t(`nodes.updates.steps.${state}` as "nodes.updates.steps.waiting")}</span>
            </li>
          );
        })}
        {packages.length > shown.length && (
          <Text as="li" tone="muted">{t("updates.apt.more", { count: packages.length - shown.length })}</Text>
        )}
      </ul>
      {mine?.status === "failed" && <p role="alert" className="update-desc">{mine.message}</p>}
    </div>
  );
}

// ReleaseCheckState is where the check for a newer release of the distribution
// stands on the card (#911): not asked, running, answered, or failed with the
// reason the hub gave.
type ReleaseCheckState =
  | { state: "idle" }
  | { state: "checking" }
  | { state: "done"; result: OsReleaseCheck }
  | { state: "error"; message: string };

// SystemCard is the design's "Ubuntu system" card: which system the node runs,
// and whether that system has updates to install (#911). The button that used
// to be drawn disabled ("Update OS", #870) is a real check: it refreshes the
// node's package lists, which is what says whether the system has updates. An
// upgrade to a newer release of the distribution is still not done by Regulus:
// the same button asks the node whether a newer release exists (the read-only
// do-release-upgrade -c, #911) and the card says so, nothing more.
// A restart that apt asked for is shown, never done.
function SystemCard({
  agent,
  info,
  run,
  busy,
  release,
  onCheck,
}: {
  agent: Agent;
  info: AptServer | undefined;
  run: AptRun | null;
  busy: boolean;
  release: ReleaseCheckState;
  onCheck: () => void;
}) {
  const t = useT();
  const system = agent.os_version ?? agent.os ?? "";
  const ready = info && info.reporting && info.supported ? info : null;
  const mine = run?.servers.find((s) => s.id === agent.id);
  const checking =
    (run?.kind === "refresh" &&
      run.state === "running" &&
      (mine?.status === "running" || mine?.status === "pending")) ||
    release.state === "checking";
  const rebootRequired = ready?.reboot_required === true;

  // One line only: what is wrong or what is waiting, and when it was last
  // checked. A system with nothing to install says nothing.
  let result = "";
  if (!info || !info.reporting) result = t("nodes.updates.system.notReporting");
  else if (!ready) result = t("nodes.updates.system.noApt");
  else if (ready.upgradable > 0)
    result =
      ready.security > 0
        ? t("nodes.updates.system.availableSecurity", { count: ready.upgradable, security: ready.security })
        : t("nodes.updates.system.available", { count: ready.upgradable });
  const checked = ready
    ? ready.refreshed_at
      ? t("updates.lastCheck", { ago: formatAgo(ready.refreshed_at, undefined, t) })
      : t("updates.version.notChecked")
    : "";

  // The distribution's release: what the node said it can do, then what the
  // last check found. A node that does not say is "not reported", never "up
  // to date".
  let releaseLine = "";
  let releaseAlert = false;
  if (release.state === "done") {
    const current = release.result.current || agent.os_version || "";
    releaseLine = release.result.newer
      ? t("nodes.updates.system.release.available", { version: release.result.version ?? "?" })
      : t("nodes.updates.system.release.none", { version: current || "?" });
  } else if (release.state === "error") {
    releaseLine = t("nodes.updates.system.release.failed", { reason: release.message });
    releaseAlert = true;
  } else if (ready && !agent.os_release) releaseLine = t("nodes.updates.system.release.notReporting");
  else if (ready && agent.os_release?.supported === false) releaseLine = t("nodes.updates.system.release.noTool");

  return (
    <div className="update-card">
      <div className="update-card-head">
        <div>
          <div className="update-title-row">
            <Dot color="var(--accent-ubuntu)" />
            <span className="update-title">{t("nodes.updates.system.title")}</span>
            {rebootRequired ? <StatusBadge variant="pill" tone="warn">{t("updates.apt.pill.reboot")}</StatusBadge> : <StatusBadge variant="pill" tone="ok">{system || "?"}</StatusBadge>}
          </div>
          {(result || checked) && (
            <p className="update-desc" role="status">
              {[result, checked].filter(Boolean).join(" ")}
            </p>
          )}
          {releaseLine && (
            <p className="update-desc" role={releaseAlert ? "alert" : "status"}>
              {releaseLine}
            </p>
          )}
        </div>
        {ready && (
          <span className="update-card-actions">
            <Button className="update-run-btn ubuntu" busy={checking} disabled={busy} onClick={onCheck}>
              {checking ? t("nodes.updates.system.checking") : t("nodes.updates.system.check")}
            </Button>
          </span>
        )}
      </div>
    </div>
  );
}

// ReadOnly is the node's version for a person without core.update, who cannot
// see the packages or start anything.
function ReadOnly({ agent, online }: { agent: Agent; online: boolean }) {
  const t = useT();
  const behind = needsUpdate(agent);
  const note = versionNote(agent, t);
  return (
    <div>
      <div className="ws-section-head">
        <span className="ws-section-title">{t("nodes.updates.title")}</span>
      </div>
      <div className="updates-stack">
        <div className="update-card">
          <div className="update-card-head">
            <div>
              <div className="update-title-row">
                <Dot color="var(--accent-mesh)" />
                <span className="update-title">{t("nodes.updates.mesh")}</span>
                <StatusBadge variant="pill" tone={behind ? "mesh" : "ok"}>{agent.version || t("nodes.badge.noVersion")}</StatusBadge>
              </div>
              <p className="update-desc">{behind ? note || t("nodes.updates.behind") : note || t("nodes.updates.current")}</p>
            </div>
          </div>
        </div>
        {online && agent.id !== HUB_ID && agent.role !== "hub" && <UnitsCard agent={agent} canRepair={false} />}
      </div>
    </div>
  );
}
