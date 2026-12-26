import { displayName } from "../AgentList";
import type { Agent, AptRun, AptServer, AptStatus, RolloutAgent, RolloutStatus } from "../api";
import { rolloutMessageText } from "../hubTexts";
import type { MessageKey, useT } from "../i18n";
import { MESH_PHASE } from "../updates/MeshCard";
import { aptCount, runMessage, type ServerRow } from "../updates/rows";

export const HUB_ID = "local";

export type BulkAction = "refresh" | "security" | "all" | "mesh" | "everything";
export type Reason =
  | "offline"
  | "updateOnly"
  | "noApt"
  | "nothingApt"
  | "hub"
  | "current"
  | "cannotMesh"
  | "unreported"
  | "nothingAll"
  | "notTried";

export interface Skip {
  id: string;
  name: string;
  reason: Reason;
  version?: string;
}

export interface Job {
  action: BulkAction;
  ids: string[];
  meshIds: string[];
  wave: number;
  lowers: boolean;
  skipped: Skip[];
  names: Record<string, string>;
  phase: "apt" | "mesh" | "end";
  aptRun?: string | null;
  meshRun?: string | null;
  notStarted: boolean;
  nothing: boolean;
}

export type Dialog =
  | { kind: "apt"; scope: "security" | "all"; everything: boolean }
  | { kind: "mesh"; everything: boolean; aptIds: string[] };

export interface NodeProgress {
  label: string;
  text: string;
  percent?: number;
  tone: "mesh" | "apt" | "failed";
  message?: string;
}

export const online = (a: Agent) => a.status === "connected" && a.update_only !== true;

export const rowOf = (a: Agent): ServerRow => ({
  id: a.id,
  name: displayName(a),
  online: online(a),
  version: a.version,
  isHub: a.id === HUB_ID,
  updateOnly: a.update_only === true,
  reportedAt: a.version ? (a.connected_at ?? a.last_seen_at ?? null) : null,
});

export const lookup = (apt: AptStatus | null, id: string): AptServer | undefined =>
  (Array.isArray(apt?.servers) ? apt.servers : []).find((s) => s.id === id);

export function aptPlan(nodes: Agent[], apt: AptStatus | null, scope: "refresh" | "security" | "all") {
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

export function meshPlan(nodes: Agent[], rollout: RolloutStatus | null) {
  const take: { agent: Agent; from: RolloutAgent }[] = [];
  const skip: Skip[] = [];
  const candidates = Array.isArray(rollout?.candidates) ? rollout.candidates : [];
  for (const a of nodes) {
    const base = { id: a.id, name: displayName(a), version: a.version || "?" };
    const from = candidates.find((c) => c.id === a.id);
    if (from) take.push({ agent: a, from });
    else if (a.id === HUB_ID) skip.push({ ...base, reason: "hub" });
    else if (a.status !== "connected") skip.push({ ...base, reason: "offline" });
    else if (!a.version) skip.push({ ...base, reason: "unreported" });
    else if (rollout && a.version === rollout.target) skip.push({ ...base, reason: "current" });
    else skip.push({ ...base, reason: "cannotMesh" });
  }
  return { take, skip };
}

export const everythingSkips = (aptSkip: Skip[], meshSkip: Skip[]): Skip[] =>
  aptSkip
    .filter((s) => meshSkip.some((m) => m.id === s.id))
    .map((s) => (s.reason === "offline" || s.reason === "updateOnly" ? s : { ...s, reason: "nothingAll" as Reason }));

export function computeNodeProgress({
  id,
  name,
  t,
  meshRunning,
  rollout,
  tiedMesh,
  aptRunning,
  apt,
  tiedApt,
}: {
  id: string;
  name: string;
  t: ReturnType<typeof useT>;
  meshRunning: boolean;
  rollout: RolloutStatus | null;
  tiedMesh: RolloutStatus | null;
  aptRunning: boolean;
  apt: AptStatus | null;
  tiedApt: AptRun | null;
}): NodeProgress | null {
  const label = t("bulk.progress", { name });
  const meshAgents = meshRunning ? rollout?.agents : tiedMesh?.agents;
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
  const aptRun = aptRunning ? apt?.run : tiedApt;
  const aptMine = aptRun?.servers.find((s) => s.id === id);
  if (!aptMine) return null;
  const message = runMessage(t, aptMine);
  const text = t(`updates.apt.status.${aptMine.status}` as MessageKey);
  if (aptMine.status === "failed") return { label, text, percent: 100, tone: "failed", message };
  if (aptMine.status === "done") return { label, text, percent: 100, tone: "apt" };
  if (aptMine.status === "skipped") return { label, text, tone: "apt", message };
  const live = aptMine.status === "running" ? aptMine.progress : undefined;
  if (live?.current) {
    const percent = live.total > 0 ? Math.round((live.done.length / live.total) * 100) : undefined;
    return { label, text: t("updates.apt.run.nowShort", { name: live.current }), percent, tone: "apt" };
  }
  return { label, text, tone: "apt" };
}
