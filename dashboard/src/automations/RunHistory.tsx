import type { AutomationRun, AutomationRunStep } from "../api";
import { Hint, StatusList, type BadgeTone } from "../components";
import { useT, type MessageKey } from "../i18n";
import { ACTIONS, CONDITIONS, REQUIRE_KINDS, TRIGGERS } from "./model";

const tone = (outcome: string): BadgeTone => (outcome === "ok" ? "ok" : outcome === "skipped" ? "warn" : "crit");

const CODES: Record<string, MessageKey> = Object.fromEntries(
  [
    "permission_denied",
    "transfers_not_supported",
    "action_failed",
    "outside_time_window",
    "nodes_unavailable",
    "node_not_found",
    "node_offline",
    "not_a_hub",
    "unsupported_condition",
    "owner_unavailable",
    "queue_full",
    "automation_changed",
    "updates_started",
    "nothing_to_upgrade",
    "apt_lists_stale",
    "requirements_unavailable",
    "requirement_unknown",
    "requirement_degraded",
    "requirement_off",
    "requirement_start_failed",
    "keep_state_failed",
    "already_running",
    "started",
    "started_keep",
    "restore_failed",
    "restored_stopped",
  ].map((c) => [c, `automations.code.${c}` as MessageKey]),
);

// The runs of one automation, newest first: what fired each, how it ended, and each step with
// the reason when it did not happen. A kind or code this release does not know is shown as sent.
export function RunHistory({ runs, nodeName }: { runs: AutomationRun[]; nodeName: (id: string) => string }) {
  const t = useT();
  if (runs.length === 0) return <Hint>{t("automations.runs.empty")}</Hint>;
  const outcome = (o: string) => (["ok", "failed", "skipped", "refused"].includes(o) ? t(`automations.outcome.${o}` as MessageKey) : o);
  const trigger = (kind: string) => {
    const known = TRIGGERS.find((x) => x.id === kind);
    return known ? t(known.label) : kind;
  };
  // "require:app", "restore:app", "condition:node_online", an action, "owner" or "run".
  const what = (kind: string) => {
    const [head, rest] = kind.split(":");
    if (head === "condition") {
      const known = CONDITIONS.find((c) => c.id === rest);
      return known ? t(known.label) : kind;
    }
    if (head === "require" || head === "requires") return t("automations.step.require");
    if (head === "restore") return t("automations.step.restore");
    if (head === "owner") return t("automations.step.owner");
    if (head === "run") return t("automations.step.run");
    const known = ACTIONS.find((a) => a.id === kind);
    return known ? t(known.label) : kind;
  };
  // A node, or "node/kind:name" for a requirement.
  const where = (target: string) => {
    const m = /^([^/]*)\/([^:]*):(.*)$/.exec(target);
    if (!m) return nodeName(target);
    const kind = REQUIRE_KINDS.find((k) => k.id === m[2]);
    return `${kind ? t(kind.label) : m[2]} ${m[3]} · ${nodeName(m[1])}`;
  };
  const step = (s: AutomationRunStep) => {
    const code = s.code ? (Object.hasOwn(CODES, s.code) ? t(CODES[s.code]) : s.code) : "";
    return [what(s.kind), s.target ? where(s.target) : "", outcome(s.result), code].filter(Boolean).join(" · ");
  };
  return (
    <StatusList
      items={runs.map((r) => ({
        key: r.id,
        tone: tone(r.outcome),
        word: outcome(r.outcome),
        children: `${trigger(r.trigger_kind)} · ${new Date(r.started_at).toLocaleString()}`,
        details: (r.steps ?? []).map(step),
      }))}
    />
  );
}
