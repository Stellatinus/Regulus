import { Hint, Notice, StatusBadge, type BadgeTone } from "../components";
import { useT } from "../i18n";
import type { DryLine, DryRun, DryStatus } from "./model";

const TONE: Record<DryStatus, BadgeTone> = { ok: "ok", warn: "warn", fail: "crit", unknown: "neutral" };

// The result of a dry run: the checks, each with a word (never colour alone), then the plan.
// It is a simulation made in the browser; nothing it lists is done (docs/automations-designer.md).
export function DryRunReport({ run }: { run: DryRun }) {
  const t = useT();
  const word = (s: DryStatus) => t(s === "ok" ? "automations.dry.statusOk" : s === "warn" ? "automations.dry.statusWarn" : s === "fail" ? "automations.dry.statusFail" : "automations.dry.statusUnknown");
  const line = (l: DryLine) => t(l.key, l.args);
  return (
    <div className="dry-report">
      <h4 className="form-label">{t("automations.dry.checks")}</h4>
      <ul className="dry-list">
        {run.checks.map((c, i) => (
          <li key={i}>
            <StatusBadge variant="pill" tone={TONE[c.status]}>
              {word(c.status)}
            </StatusBadge>
            <span>{line(c)}</span>
          </li>
        ))}
      </ul>
      <Notice kind={run.runnable ? "info" : "warn"} box>
        {run.runnable ? t("automations.dry.runnable") : t("automations.dry.blocked")}
      </Notice>
      <h4 className="form-label">{t("automations.dry.planTitle")}</h4>
      {run.runnable && run.plan.length > 0 ? (
        <ol className="dry-plan">
          {run.plan.map((p, i) => (
            <li key={i}>{line(p)}</li>
          ))}
        </ol>
      ) : (
        <Hint>{t("automations.dry.planEmpty")}</Hint>
      )}
    </div>
  );
}
