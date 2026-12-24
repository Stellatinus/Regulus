import type { AutomationRun, AutomationRunStep } from "../api";
import { Hint, StatusList, type BadgeTone } from "../components";
import { useT, type MessageKey } from "../i18n";
import { ACTIONS, CONDITIONS, TRIGGERS } from "./model";

const tone = (outcome: string): BadgeTone => (outcome === "ok" ? "ok" : outcome === "skipped" ? "warn" : "crit");

const CODES: Record<string, MessageKey> = Object.fromEntries(
  ["permission_denied", "action_failed", "outside_time_window", "nodes_unavailable", "node_not_found", "node_offline", "not_a_hub", "unsupported_condition"].map((c) => [c, `automations.code.${c}` as MessageKey]),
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
  const step = (s: AutomationRunStep) => {
    const condition = s.kind.startsWith("condition:") ? CONDITIONS.find((c) => `condition:${c.id}` === s.kind) : undefined;
    const known = condition ?? ACTIONS.find((a) => a.id === s.kind);
    const parts = [known ? t(known.label) : s.kind, s.target ? nodeName(s.target) : "", outcome(s.result), s.code ? (Object.hasOwn(CODES, s.code) ? t(CODES[s.code]) : s.code) : ""];
    return parts.filter(Boolean).join(" · ");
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
