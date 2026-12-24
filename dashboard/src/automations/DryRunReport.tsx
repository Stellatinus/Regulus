import { Hint, Notice, StatusList, type BadgeTone } from "../components";
import { useT } from "../i18n";
import type { DryLine, DryRun, DryStatus } from "./model";

const TONE: Record<DryStatus, BadgeTone> = { ok: "ok", warn: "warn", fail: "crit", unknown: "neutral" };

// The result of a dry run: who made it (the hub, unless `error` says why it could not), the checks, each with a word (never colour alone),
// then the plan. Nothing it lists is done (docs/automations-designer.md).
export function DryRunReport({ run, error }: { run: DryRun; error?: string }) {
  const t = useT();
  const word = (s: DryStatus) => t(s === "ok" ? "automations.dry.statusOk" : s === "warn" ? "automations.dry.statusWarn" : s === "fail" ? "automations.dry.statusFail" : "automations.dry.statusUnknown");
  const line = (l: DryLine) => t(l.key, l.args);
  return (
    <div className="dry-report">
      {error ? (
        <Notice kind="warn" box>
          {t("automations.dry.hubFailed", { error })}
        </Notice>
      ) : (
        <Hint>{t("automations.dry.fromHub")}</Hint>
      )}
      <h4 className="form-label">{t("automations.dry.checks")}</h4>
      <StatusList items={run.checks.map((c, i) => ({ key: i, tone: TONE[c.status], word: word(c.status), children: line(c) }))} />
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
