import type { Agent } from "../api";
import type { MessageKey } from "../i18n";

// The automation model the designer writes (docs/automations-designer.md, #476, #803).
//
// A definition is plain data with a `version`. Version 1 has one trigger, at most one
// condition, requirements (things on nodes the automation needs, with a policy for when
// one is off) and an ordered list of actions. The runtime that would evaluate it does
// not exist yet, so a definition is a DRAFT kept in this browser: it never runs, and the
// page never says it does (UX-2, UX-3).

export const DEFINITION_VERSION = 1;

// The three trigger families of v1 (maintainer's decision, 2026-12-14). Thresholds on raw
// metrics are not one of them: what is built for them is the alert (docs/alerts.md).
export type TriggerFamily = "schedule" | "alert" | "event";
export type TriggerKind = "schedule.cron" | "schedule.daily" | "alert.opened" | "alert.resolved" | "event.app_update_available" | "event.job_finished";

export interface TriggerOption {
  id: TriggerKind;
  family: TriggerFamily;
  label: MessageKey;
}

export const TRIGGER_FAMILIES: { id: TriggerFamily; label: MessageKey }[] = [
  { id: "schedule", label: "automations.family.schedule" },
  { id: "alert", label: "automations.family.alert" },
  { id: "event", label: "automations.family.event" },
];

export const TRIGGERS: TriggerOption[] = [
  { id: "schedule.cron", family: "schedule", label: "automations.trigger.cron" },
  { id: "schedule.daily", family: "schedule", label: "automations.trigger.daily" },
  { id: "alert.opened", family: "alert", label: "automations.trigger.alertOpened" },
  { id: "alert.resolved", family: "alert", label: "automations.trigger.alertResolved" },
  { id: "event.app_update_available", family: "event", label: "automations.trigger.appUpdate" },
  { id: "event.job_finished", family: "event", label: "automations.trigger.jobFinished" },
];

// The parameter of a trigger: what a "schedule.cron" runs on, the time of a daily one, the
// alert condition of docs/alerts.md, the kind of job.
export const ALERT_CONDITIONS: { id: string; label: MessageKey }[] = [
  { id: "any", label: "automations.alertCondition.any" },
  { id: "agent_offline", label: "automations.alertCondition.agentOffline" },
  { id: "disk_full", label: "automations.alertCondition.diskFull" },
  { id: "memory_high", label: "automations.alertCondition.memoryHigh" },
  { id: "cpu_high", label: "automations.alertCondition.cpuHigh" },
  { id: "certificate_ending", label: "automations.alertCondition.certificateEnding" },
  { id: "update_failed", label: "automations.alertCondition.updateFailed" },
  { id: "hub_lock_lost", label: "automations.alertCondition.hubLockLost" },
  { id: "units_behind", label: "automations.alertCondition.unitsBehind" },
  { id: "automation_restore_failed", label: "automations.alertCondition.restoreFailed" },
];

export const JOBS: { id: string; label: MessageKey }[] = [
  { id: "any", label: "automations.job.any" },
  { id: "rollout", label: "automations.job.rollout" },
  { id: "apt", label: "automations.job.apt" },
  { id: "backup", label: "automations.job.backup" },
];

export interface TriggerDef {
  kind: TriggerKind;
  // cron: the five fields; daily: HH:MM; alert.*: an alert condition id or "any"; event.job_finished: a job id or "any".
  param: string;
}

export type ConditionKind = "always" | "node_online" | "hubs_only" | "time_window";

export const CONDITIONS: { id: ConditionKind; label: MessageKey }[] = [
  { id: "always", label: "automations.condition.always" },
  { id: "hubs_only", label: "automations.condition.hubs" },
  { id: "node_online", label: "automations.condition.online" },
  { id: "time_window", label: "automations.condition.window" },
];

export interface ConditionDef {
  kind: ConditionKind;
  // time_window only: HH:MM, local time of the hub.
  from?: string;
  to?: string;
}

export type RequireKind = "app" | "container" | "service" | "plugin";
export const REQUIRE_KINDS: { id: RequireKind; label: MessageKey }[] = [
  { id: "app", label: "automations.requireKind.app" },
  { id: "container", label: "automations.requireKind.container" },
  { id: "service", label: "automations.requireKind.service" },
  { id: "plugin", label: "automations.requireKind.plugin" },
];

// What to do when a required thing is off (#803): start it and leave it running, start it
// and stop it again after the last step ("keep the state"), or fail the run with a message.
export type OffPolicy = "start" | "keep" | "fail";
export const POLICIES: { id: OffPolicy; label: MessageKey }[] = [
  { id: "start", label: "automations.policy.start" },
  { id: "keep", label: "automations.policy.keep" },
  { id: "fail", label: "automations.policy.fail" },
];

export interface RequireDef {
  // An agent id, as the Nodes page knows it ("local" is the hub's own server).
  node: string;
  kind: RequireKind;
  name: string;
  whenOff: OffPolicy;
}

// The actions v1 offers. None restarts a machine or upgrades a distribution (UPD-8), and none
// runs a command a person typed (ARCH-4). Each runs with at most what its owner holds (SEC-5),
// and the ones in `permission` need that permission and a step-up when the automation is
// enabled or changed (SEC-4).
export type ActionKind = "notify" | "node.updates" | "app.start" | "app.stop";

export interface ActionOption {
  id: ActionKind;
  label: MessageKey;
  // The permission the owner must hold for this action ("" for none).
  permission: string;
  // Whether the action needs a node (and an app name for the app actions).
  needsNode: boolean;
  needsName: boolean;
}

export const ACTIONS: ActionOption[] = [
  { id: "notify", label: "automations.action.notify", permission: "", needsNode: false, needsName: false },
  { id: "node.updates", label: "automations.action.updates", permission: "core.update", needsNode: true, needsName: false },
  { id: "app.start", label: "automations.action.appStart", permission: "apps.manage", needsNode: true, needsName: true },
  { id: "app.stop", label: "automations.action.appStop", permission: "apps.manage", needsNode: true, needsName: true },
];

export interface ActionDef {
  kind: ActionKind;
  // An agent id; "" for an action that needs no node.
  node: string;
  // The app of app.start and app.stop.
  name: string;
  // A free line: the text of a message, or a note. Never a secret (SEC-6) and never a command.
  detail: string;
}

export interface Automation {
  version: typeof DEFINITION_VERSION;
  id: string;
  name: string;
  // True only for an automation the hub has enabled; a local draft is never enabled.
  enabled: boolean;
  // "all" or an agent id: the nodes the trigger and the condition look at.
  node: string;
  trigger: TriggerDef;
  condition: ConditionDef;
  requires: RequireDef[];
  actions: ActionDef[];
}

// What an action of v1 needs from its owner, for the page and the docs.
export const actionOption = (kind: ActionKind): ActionOption => ACTIONS.find((a) => a.id === kind) ?? ACTIONS[0];
export const triggerOption = (kind: TriggerKind): TriggerOption => TRIGGERS.find((a) => a.id === kind) ?? TRIGGERS[0];

// As the hub computes it (RequiredPermissions): an app requirement needs apps.manage too.
export const needsStepUpPermissions = (a: Automation): string[] => [...new Set([...a.requires.map((q) => (q.kind === "app" ? "apps.manage" : "")), ...a.actions.map((x) => actionOption(x.kind).permission)].filter(Boolean))];

const TIME = /^([01]\d|2[0-3]):[0-5]\d$/;
export const isTime = (v: string): boolean => TIME.test(v);

// The bounds of minute, hour, day of month, month and day of week (0 and 7 are both Sunday).
const CRON_FIELDS: [number, number][] = [[0, 59], [0, 23], [1, 31], [1, 12], [0, 7]];

const cronNumber = (v: string, lo: number, hi: number): boolean => /^\d{1,2}$/.test(v) && Number(v) >= lo && Number(v) <= hi;

// A copy of the hub's rule (internal/automation), tested on the same cases: five fields, each
// a list of "*", a number or an ascending range; "/step" only after "*" or a range.
export const isCron = (v: string): boolean => {
  const parts = v.trim().split(/\s+/);
  return (
    parts.length === CRON_FIELDS.length &&
    parts.every((field, i) => {
      const [lo, hi] = CRON_FIELDS[i];
      return field.split(",").every((item) => {
        const m = /^(?:(\*)|(\d+)(?:-(\d+))?)(?:\/(\d+))?$/.exec(item);
        if (!m) return false;
        const [, star, from, to, step] = m;
        if (!star && !cronNumber(from, lo, hi)) return false;
        if (to !== undefined && !cronNumber(to, Number(from), hi)) return false;
        return step === undefined || ((!!star || to !== undefined) && cronNumber(step, 1, hi));
      });
    })
  );
};

export const defaultParam = (kind: TriggerKind): string => {
  switch (kind) {
    case "schedule.cron":
      return "0 3 * * *";
    case "schedule.daily":
      return "03:00";
    default:
      return "any";
  }
};

export const blankAction = (): ActionDef => ({ kind: "notify", node: "", name: "", detail: "" });
export const blankRequire = (node: string): RequireDef => ({ node, kind: "app", name: "", whenOff: "start" });

export function blankAutomation(name = ""): Automation {
  return {
    version: DEFINITION_VERSION,
    id: `auto-${Date.now().toString(36)}`,
    name,
    enabled: false,
    node: "all",
    trigger: { kind: "alert.opened", param: "agent_offline" },
    condition: { kind: "always" },
    requires: [],
    actions: [blankAction()],
  };
}

// The hub leaves empty fields out of what it returns (no `requires` on an automation that has
// none, no `node`, `name` or `detail` on an action): give them their empty values before use.
export function normalizeAutomation(a: Automation): Automation {
  const raw = a as Partial<Automation>;
  return {
    ...a,
    enabled: raw.enabled === true,
    trigger: { ...a.trigger, param: a.trigger.param ?? "" },
    condition: raw.condition ?? { kind: "always" },
    requires: (raw.requires ?? []).map((q) => ({ ...q, whenOff: q.whenOff ?? "start" })),
    actions: (raw.actions ?? []).map((x) => ({ ...x, node: x.node ?? "", name: x.name ?? "", detail: x.detail ?? "" })),
  };
}

// The hub's bounds (internal/automation/model.go): the editor refuses what the hub would.
export const MAX_ITEMS = 32;
const tooLong = (v: string, max: number): boolean => new TextEncoder().encode(v).length > max;

// A trigger the hub has no source for yet: it can be saved as a draft, never enabled
// (internal/automation, TriggerAvailable).
export const triggerAvailable = (kind: string): boolean => kind !== "event.app_update_available";

// A name is valid when the draft can be saved: a name, a trigger parameter that fits its
// kind, a window with two times, and every action and requirement complete.
export function problems(a: Automation): string[] {
  const out: string[] = [];
  if (a.name.trim() === "") out.push("name");
  if (a.trigger.kind === "schedule.cron" && !isCron(a.trigger.param)) out.push("cron");
  if (a.trigger.kind === "schedule.daily" && !isTime(a.trigger.param)) out.push("daily");
  if (a.condition.kind === "time_window" && !(isTime(a.condition.from ?? "") && isTime(a.condition.to ?? ""))) out.push("window");
  if (a.actions.length === 0) out.push("actions");
  if (a.requires.some((r) => r.name.trim() === "" || r.node === "")) out.push("requires");
  if (a.actions.some((x) => actionOption(x.kind).needsName && x.name.trim() === "")) out.push("actionName");
  // The hub's validator also asks for these (internal/automation, Validate).
  if (a.actions.some((x) => x.kind === "notify" && x.detail.trim() === "")) out.push("detail");
  if (a.actions.some((x) => actionOption(x.kind).needsNode && x.node === "")) out.push("actionNode");
  if (a.requires.length > MAX_ITEMS || a.actions.length > MAX_ITEMS) out.push("count");
  const long =
    tooLong(a.trigger.param, 256) ||
    a.requires.some((r) => tooLong(r.name, 128)) ||
    a.actions.some((x) => tooLong(x.name, 128) || tooLong(x.detail, 1024));
  if (long) out.push("length");
  return out;
}

// ---- storage: drafts kept in this browser ----------------------------------------------
// Drafts that an earlier release saved here; the page offers to import them into the hub.
// Nothing secret is ever in a draft (SEC-6).

const KEY = "regulus.automations.v1";

const isStr = (v: unknown): v is string => typeof v === "string";

// parse reads one stored draft; what it does not recognise (another version, an unknown
// kind) is left out, never guessed.
export function parseAutomation(raw: unknown): Automation | null {
  if (typeof raw !== "object" || raw === null) return null;
  const r = raw as Record<string, unknown>;
  if (r.version !== DEFINITION_VERSION || !isStr(r.id) || !isStr(r.name) || !isStr(r.node)) return null;
  const t = r.trigger as Record<string, unknown> | undefined;
  const c = r.condition as Record<string, unknown> | undefined;
  if (!t || !c || !TRIGGERS.some((x) => x.id === t.kind) || !isStr(t.param)) return null;
  if (!CONDITIONS.some((x) => x.id === c.kind)) return null;
  if (!Array.isArray(r.requires) || !Array.isArray(r.actions)) return null;
  const requires: RequireDef[] = [];
  for (const q of r.requires as Record<string, unknown>[]) {
    if (!q || !isStr(q.node) || !isStr(q.name) || !REQUIRE_KINDS.some((x) => x.id === q.kind) || !POLICIES.some((x) => x.id === q.whenOff)) return null;
    requires.push({ node: q.node, kind: q.kind as RequireKind, name: q.name, whenOff: q.whenOff as OffPolicy });
  }
  const actions: ActionDef[] = [];
  for (const x of r.actions as Record<string, unknown>[]) {
    if (!x || !ACTIONS.some((o) => o.id === x.kind) || !isStr(x.node) || !isStr(x.name) || !isStr(x.detail)) return null;
    actions.push({ kind: x.kind as ActionKind, node: x.node, name: x.name, detail: x.detail });
  }
  return {
    version: DEFINITION_VERSION,
    id: r.id,
    name: r.name,
    enabled: false,
    node: r.node,
    trigger: { kind: t.kind as TriggerKind, param: t.param },
    condition: { kind: c.kind as ConditionKind, from: isStr(c.from) ? c.from : undefined, to: isStr(c.to) ? c.to : undefined },
    requires,
    actions,
  };
}

export function loadAutomations(): Automation[] {
  try {
    const parsed: unknown = JSON.parse(window.localStorage.getItem(KEY) ?? "[]");
    return Array.isArray(parsed) ? parsed.map(parseAutomation).filter((a): a is Automation => a !== null) : [];
  } catch {
    return [];
  }
}

export function saveAutomations(list: Automation[]): void {
  try {
    window.localStorage.setItem(KEY, JSON.stringify(list));
  } catch {
    // not saved
  }
}

// ---- dry run ------------------------------------------------------------------------------
// The decision of 2026-12-14: a dry run simulates the evaluation of the trigger and the
// condition, verifies the requirements and prints the plan of the actions, without executing
// anything. The hub does it for a saved automation; this is the browser's simulation from
// what the dashboard already knows (the list of nodes), for a new draft or when the hub
// cannot answer, and the page says which of the two it shows. A fact the dashboard does not
// have is "not reported", never ok (UX-2).

export type DryStatus = "ok" | "warn" | "fail" | "unknown";
export interface DryLine {
  status: DryStatus;
  key: MessageKey;
  args?: Record<string, string | number>;
}
export interface DryRun {
  checks: DryLine[];
  plan: DryLine[];
  // False when a check failed: the run would stop before its actions.
  runnable: boolean;
}

const minutes = (hhmm: string): number => Number(hhmm.slice(0, 2)) * 60 + Number(hhmm.slice(3, 5));

export function insideWindow(from: string, to: string, now: Date): boolean {
  const n = now.getHours() * 60 + now.getMinutes();
  const a = minutes(from);
  const b = minutes(to);
  return a <= b ? n >= a && n < b : n >= a || n < b;
}

// words gives the names the report shows: a node's, and the word for a kind of requirement.
export interface DryWords {
  node: (id: string) => string;
  kind: (k: RequireKind) => string;
  trigger: (k: TriggerKind) => string;
}

export function dryRun(a: Automation, agents: Agent[] | null, words: DryWords, now: Date = new Date()): DryRun {
  const nodeName = words.node;
  const checks: DryLine[] = [];
  const find = (id: string) => agents?.find((x) => x.id === id);
  const online = (x: Agent) => x.status === "connected" || x.status === "stale";

  // 1. the trigger
  const trig = a.trigger;
  if (trig.kind === "schedule.cron") {
    checks.push(isCron(trig.param) ? { status: "ok", key: "automations.dry.cron", args: { expr: trig.param } } : { status: "fail", key: "automations.dry.cronBad", args: { expr: trig.param } });
  } else if (trig.kind === "schedule.daily") {
    checks.push(isTime(trig.param) ? { status: "ok", key: "automations.dry.daily", args: { time: trig.param } } : { status: "fail", key: "automations.dry.dailyBad", args: { time: trig.param } });
  } else if (trig.kind === "alert.opened" || trig.kind === "alert.resolved") {
    checks.push({ status: "ok", key: trig.kind === "alert.opened" ? "automations.dry.alertOpened" : "automations.dry.alertResolved", args: { condition: trig.param } });
  } else {
    checks.push({ status: "ok", key: trig.kind === "event.job_finished" ? "automations.dry.jobFinished" : "automations.dry.appUpdate", args: { job: trig.param } });
  }

  // 2. the condition, on what the dashboard knows now
  const cond = a.condition;
  if (cond.kind === "always") {
    checks.push({ status: "ok", key: "automations.dry.condAlways" });
  } else if (cond.kind === "time_window") {
    if (!isTime(cond.from ?? "") || !isTime(cond.to ?? "")) checks.push({ status: "fail", key: "automations.dry.windowBad" });
    else checks.push({ status: insideWindow(cond.from!, cond.to!, now) ? "ok" : "warn", key: insideWindow(cond.from!, cond.to!, now) ? "automations.dry.windowInside" : "automations.dry.windowOutside", args: { from: cond.from!, to: cond.to! } });
  } else if (agents === null) {
    checks.push({ status: "unknown", key: "automations.dry.nodesUnknown" });
  } else {
    const scope = a.node === "all" ? agents : agents.filter((x) => x.id === a.node);
    if (scope.length === 0) {
      checks.push({ status: "fail", key: "automations.dry.nodeMissing", args: { node: nodeName(a.node) } });
    } else if (cond.kind === "node_online") {
      const off = scope.filter((x) => !online(x));
      checks.push(off.length === 0 ? { status: "ok", key: "automations.dry.condOnline" } : { status: "warn", key: "automations.dry.condOffline", args: { nodes: off.map((x) => nodeName(x.id)).join(", ") } });
    } else {
      const hubs = scope.filter((x) => x.role === "hub");
      checks.push(hubs.length > 0 ? { status: "ok", key: "automations.dry.condHubs", args: { count: hubs.length } } : { status: "warn", key: "automations.dry.condNoHub" });
    }
  }

  // 3. the requirements: the node must exist and be connected; the thing itself is not
  // reported to the dashboard, so its state is "not reported" and the policy says what the
  // run would do (#803).
  for (const q of a.requires) {
    const node = find(q.node);
    const args = { kind: words.kind(q.kind), name: q.name || "?", node: nodeName(q.node) };
    if (agents === null) checks.push({ status: "unknown", key: "automations.dry.nodesUnknown" });
    else if (!node) checks.push({ status: "fail", key: "automations.dry.reqNodeMissing", args });
    else if (!online(node)) checks.push({ status: "fail", key: "automations.dry.reqNodeOffline", args });
    else checks.push({ status: "unknown", key: q.whenOff === "fail" ? "automations.dry.reqUnknownFail" : "automations.dry.reqUnknown", args });
  }

  // 4. the plan: what the run would do, in order, without doing it
  const plan: DryLine[] = [];
  for (const q of a.requires) {
    const args = { kind: words.kind(q.kind), name: q.name || "?", node: nodeName(q.node) };
    plan.push({ status: "ok", key: q.whenOff === "start" ? "automations.plan.reqStart" : q.whenOff === "keep" ? "automations.plan.reqKeep" : "automations.plan.reqFail", args });
  }
  for (const x of a.actions) {
    const o = actionOption(x.kind);
    const args = { node: x.node ? nodeName(x.node) : nodeName(a.node), name: x.name || "?", detail: x.detail || "-" };
    plan.push({ status: "ok", key: x.kind === "notify" ? "automations.plan.notify" : x.kind === "node.updates" ? "automations.plan.updates" : x.kind === "app.start" ? "automations.plan.appStart" : "automations.plan.appStop", args: { ...args, permission: o.permission } });
  }
  for (const q of a.requires) {
    if (q.whenOff === "keep") plan.push({ status: "ok", key: "automations.plan.restore", args: { kind: words.kind(q.kind), name: q.name || "?", node: nodeName(q.node) } });
  }
  return { checks, plan, runnable: checks.every((c) => c.status !== "fail") };
}

// The hub's report, ready to show: it names "all the nodes", triggers and kinds of requirement by
// their ids, which are words of the interface here.
export function fromHubReport(rep: { checks?: unknown[] | null; plan?: unknown[] | null; runnable: boolean }, words: DryWords): DryRun {
  const line = (l: DryLine): DryLine => {
    if (!l.args) return l;
    const args = { ...l.args };
    if (args.node === "all") args.node = words.node("all");
    const kind = REQUIRE_KINDS.find((k) => k.id === args.kind);
    if (kind) args.kind = words.kind(kind.id);
    const trigger = TRIGGERS.find((k) => k.id === args.kind);
    if (trigger) args.kind = words.trigger(trigger.id);
    return { ...l, args };
  };
  return { checks: ((rep.checks ?? []) as DryLine[]).map(line), plan: ((rep.plan ?? []) as DryLine[]).map(line), runnable: rep.runnable };
}
