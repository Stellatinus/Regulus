import { type AptRun } from "../api";
import { formatAgo } from "../format";
import { useT, type MessageKey } from "../i18n";
import { Button, Notice } from "../components";
import { runMessage } from "./rows";

export function AptRunView({
  run,
  names,
  onStop,
  busy,
}: {
  run: AptRun;
  names: Record<string, string>;
  onStop: () => void;
  busy: boolean;
}) {
  const t = useT();
  const title =
    run.kind === "refresh"
      ? t("updates.apt.run.refresh")
      : run.scope === "security"
        ? t("updates.apt.run.applySecurity")
        : t("updates.apt.run.applyAll");
  return (
    <div role="group" aria-label={t("updates.apt.run.label")}>
      <Notice kind="success">
        <strong>{title}</strong>: {t(`updates.apt.run.${run.state}` as MessageKey)}
        {run.finished_at ? ` (${formatAgo(run.finished_at, undefined, t)})` : ""}
      </Notice>
      <ul>
        {run.servers.map((s) => {
          const message = runMessage(t, s);
          return (
            <li key={s.id}>
              {t(message ? "updates.apt.run.rowMessage" : "updates.apt.run.row", {
                name: names[s.id] || s.hostname || s.id,
                status: t(`updates.apt.status.${s.status}` as MessageKey),
                message: message ?? "",
              })}
            </li>
          );
        })}
      </ul>
      {run.state === "running" && (
        <p className="row-actions">
          <Button onClick={onStop} disabled={busy}>
            {t("updates.apt.stop")}
          </Button>
        </p>
      )}
    </div>
  );
}
