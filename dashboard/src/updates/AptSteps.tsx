import type { AptPackage, AptProgress, AptRun } from "../api";
import { Button, StatusBadge, Text } from "../components";
import { useT } from "../i18n";

// A package list shown while apt works: more than this are summarised.
const LIST_SHOWN = 12;

// AptSteps lists the packages an apply was asked to upgrade, and says for each
// whether it is done. While it works the root helper reports the package apt is
// on and the ones it has finished (#871), which the hub keeps with the run and
// this list shows as it changes: done, being installed now, waiting.
export function AptSteps({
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
