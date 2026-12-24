import { describe, expect, it } from "vitest";
import type { Agent } from "../api";
import rawCases from "../../../internal/automation/testdata/v1_cases.json?raw";
import { ACTIONS, ALERT_CONDITIONS, TRIGGERS, blankAutomation, dryRun, insideWindow, isCron, isTime, needsStepUpPermissions, parseAutomation, problems, type Automation, type DryWords, normalizeAutomation, triggerAvailable } from "./model";

const words: DryWords = { node: (id) => (id === "all" ? "all nodes" : id), kind: (k) => k, trigger: (k) => k };
const agent = (id: string, status: Agent["status"], role = "agent"): Agent => ({ id, status, role, version: "1", connected_at: null, last_heartbeat: null, metrics_at: null, uptime_seconds: null });

const draft = (over: Partial<Automation> = {}): Automation => ({ ...blankAutomation("x"), ...over });

describe("the automation model, version 1", () => {
  it("offers exactly the three trigger families of the maintainer's decision, and no raw-metric threshold", () => {
    expect([...new Set(TRIGGERS.map((t) => t.family))].sort()).toEqual(["alert", "event", "schedule"]);
    expect(TRIGGERS.map((t) => t.id)).not.toContain("cpu_high");
    expect(TRIGGERS.map((t) => t.id).filter((id) => /metric|threshold/.test(id))).toEqual([]);
  });

  it("offers no action that restarts a machine or runs a typed command (UPD-8, ARCH-4)", () => {
    expect(ACTIONS.map((a) => a.id).sort()).toEqual(["app.start", "app.stop", "node.updates", "notify"]);
  });

  it("validates cron and times", () => {
    expect(isCron("0 3 * * *")).toBe(true);
    expect(isCron("*/5 8-18 * * 1,2")).toBe(true);
    expect(isCron("0 3 * *")).toBe(false);
    expect(isCron("@daily")).toBe(false);
    expect(isTime("03:00")).toBe(true);
    expect(isTime("24:00")).toBe(false);
    expect(isTime("3:00")).toBe(false);
  });

  // The hub's validator is the authority; these cases are read by its tests too (ARCH-6).
  it("agrees with the hub on cron, times and alert conditions", () => {
    const cases = JSON.parse(rawCases) as { cron: { valid: string[]; invalid: string[] }; time: { valid: string[]; invalid: string[] }; alertConditions: string[] };
    for (const v of cases.cron.valid) expect(isCron(v), v).toBe(true);
    for (const v of cases.cron.invalid) expect(isCron(v), v).toBe(false);
    for (const v of cases.time.valid) expect(isTime(v), v).toBe(true);
    for (const v of cases.time.invalid) expect(isTime(v), v).toBe(false);
    expect(ALERT_CONDITIONS.map((c) => c.id)).toEqual(["any", ...cases.alertConditions]);
  });

  it("is a draft that cannot be enabled, and needs a name, a valid parameter and complete steps to save", () => {
    const a = blankAutomation("");
    expect(a.enabled).toBe(false);
    expect(a.version).toBe(1);
    expect(problems(a)).toEqual(["name", "detail"]);
    expect(problems({ ...a, name: "n" })).toEqual(["detail"]);
    a.actions = [{ ...a.actions[0], detail: "hi" }];
    expect(problems(a)).toEqual(["name"]);
    expect(problems({ ...a, name: "n", trigger: { kind: "schedule.cron", param: "no" } })).toEqual(["cron"]);
    expect(problems({ ...a, name: "n", condition: { kind: "time_window", from: "08:00" } })).toEqual(["window"]);
    expect(problems({ ...a, name: "n", requires: [{ node: "local", kind: "app", name: " ", whenOff: "start" }] })).toEqual(["requires"]);
    expect(problems({ ...a, name: "n", actions: [{ kind: "app.start", node: "local", name: "", detail: "" }] })).toEqual(["actionName"]);
    expect(problems({ ...a, name: "n", actions: [{ kind: "node.updates", node: "", name: "", detail: "" }] })).toEqual(["actionNode"]);
    expect(problems({ ...a, name: "n", actions: [{ kind: "notify", node: "", name: "", detail: "hi" }] })).toEqual([]);
  });

  it("lists the permissions its actions need once each", () => {
    const a = draft({ actions: [{ kind: "app.start", node: "n", name: "a", detail: "" }, { kind: "app.stop", node: "n", name: "a", detail: "" }, { kind: "node.updates", node: "n", name: "", detail: "" }, { kind: "notify", node: "", name: "", detail: "" }] });
    expect(needsStepUpPermissions(a).sort()).toEqual(["apps.manage", "core.update"]);
  });

  it("round-trips through JSON and refuses what it does not recognise, never guessing", () => {
    const a = draft({ requires: [{ node: "local", kind: "service", name: "scrub", whenOff: "keep" }] });
    expect(parseAutomation(JSON.parse(JSON.stringify(a)))).toEqual({ ...a, condition: { kind: "always", from: undefined, to: undefined } });
    expect(parseAutomation({ ...a, version: 2 })).toBeNull();
    expect(parseAutomation({ ...a, trigger: { kind: "metric.cpu", param: "85" } })).toBeNull();
    expect(parseAutomation({ ...a, requires: [{ node: "n", kind: "app", name: "a", whenOff: "explode" }] })).toBeNull();
    expect(parseAutomation({ ...a, enabled: true })?.enabled).toBe(false);
    expect(parseAutomation("junk")).toBeNull();
  });
});

describe("the dry run (decision of 2026-12-14)", () => {
  const now = new Date(2026, 11, 14, 23, 30);

  it("computes a time window across midnight", () => {
    expect(insideWindow("22:00", "06:00", now)).toBe(true);
    expect(insideWindow("08:00", "22:00", now)).toBe(false);
    expect(insideWindow("08:00", "23:31", now)).toBe(true);
  });

  it("checks the trigger and the condition, and plans the actions in order, without anything to execute", () => {
    const a = draft({ trigger: { kind: "schedule.daily", param: "03:00" }, condition: { kind: "time_window", from: "08:00", to: "22:00" }, actions: [{ kind: "notify", node: "", name: "", detail: "hi" }] });
    const run = dryRun(a, [agent("local", "connected", "hub")], words, now);
    expect(run.checks.map((c) => c.key)).toEqual(["automations.dry.daily", "automations.dry.windowOutside"]);
    expect(run.checks[1].status).toBe("warn");
    expect(run.plan.map((p) => p.key)).toEqual(["automations.plan.notify"]);
    expect(run.runnable).toBe(true);
  });

  it("verifies requires: an unknown or disconnected node fails, a connected one says the thing's state is not reported (UX-2)", () => {
    const req = (node: string) => draft({ node: "local", requires: [{ node, kind: "app", name: "indexer", whenOff: "keep" }] });
    const agents = [agent("local", "connected", "hub"), agent("b", "offline")];
    expect(dryRun(req("zz"), agents, words, now).checks.at(-1)).toMatchObject({ status: "fail", key: "automations.dry.reqNodeMissing" });
    expect(dryRun(req("b"), agents, words, now).checks.at(-1)).toMatchObject({ status: "fail", key: "automations.dry.reqNodeOffline" });
    const ok = dryRun(req("local"), agents, words, now);
    expect(ok.checks.at(-1)).toMatchObject({ status: "unknown", key: "automations.dry.reqUnknown" });
    expect(ok.runnable).toBe(true);
    // keep the state: start for the run, then stop it again
    expect(ok.plan.map((p) => p.key)).toEqual(["automations.plan.reqKeep", "automations.plan.notify", "automations.plan.restore"]);
    // the policy "fail" says the run would fail if it is off
    const failing = draft({ node: "local", requires: [{ node: "local", kind: "app", name: "indexer", whenOff: "fail" }] });
    expect(dryRun(failing, agents, words, now).checks.at(-1)?.key).toBe("automations.dry.reqUnknownFail");
  });

  it("never reports ok for what it cannot see: no list of nodes means not reported", () => {
    const a = draft({ condition: { kind: "node_online" }, requires: [{ node: "local", kind: "app", name: "x", whenOff: "start" }] });
    const run = dryRun(a, null, words, now);
    expect(run.checks.filter((c) => c.key === "automations.dry.nodesUnknown")).toHaveLength(2);
    expect(run.checks.every((c) => c.status !== "ok" || c.key.startsWith("automations.dry.alert"))).toBe(true);
  });
});

describe("round trip with the hub (#1286)", () => {
  it("reads back unchanged what the hub returns without its empty fields", () => {
    const a = blankAutomation("n");
    a.actions = [{ kind: "notify", node: "", name: "", detail: "hi" }, { kind: "node.updates", node: "all", name: "", detail: "" }];
    const hub = JSON.parse(JSON.stringify(a, (k, v: unknown) => (v === "" || (k === "requires" && Array.isArray(v) && v.length === 0) ? undefined : v))) as typeof a;
    expect(hub.requires).toBeUndefined();
    expect(normalizeAutomation(hub)).toEqual(a);
  });

  it("refuses what the hub's bounds refuse", () => {
    const a = blankAutomation("n");
    a.actions = [{ kind: "app.start", node: "local", name: "\u{1F600}".repeat(40), detail: "" }];
    expect(problems(a)).toEqual(["length"]);
    a.actions = Array.from({ length: 33 }, () => ({ kind: "notify" as const, node: "", name: "", detail: "x" }));
    expect(problems(a)).toEqual(["count"]);
    expect(triggerAvailable("event.app_update_available")).toBe(false);
  });
});
