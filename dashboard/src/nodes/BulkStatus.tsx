import { Button, Notice, ProgressBar, Row, Text } from "../components";
import { rolloutMessageText } from "../hubTexts";
import { useT, type MessageKey } from "../i18n";
import { runMessage } from "../updates/rows";
import type { Bulk } from "./BulkUpdates";
import type { BulkAction, Job, NodeProgress, Skip } from "./bulkPlan";

const ACTION_LABEL: Record<BulkAction, MessageKey> = {
  refresh: "bulk.refresh",
  security: "bulk.upgradeSecurity",
  all: "bulk.upgradeAll",
  mesh: "bulk.mesh",
  everything: "bulk.updateAll",
};

export function BulkActions({ bulk }: { bulk: Bulk }) {
  const t = useT();
  const off = bulk.working;
  const aptOff = off || !bulk.aptReady;
  const hubFirst = bulk.rollout?.hub_updating === true;
  return (
    <>
      {!bulk.aptMissing && (
        <>
          <Button variant="action" disabled={aptOff} onClick={() => bulk.ask("refresh")}>
            {t("bulk.refresh")}
          </Button>
          <Button variant="action" disabled={aptOff} onClick={() => bulk.ask("all")}>
            {t("bulk.upgradeAll")}
          </Button>
          <Button variant="action" disabled={aptOff} onClick={() => bulk.ask("security")}>
            {t("bulk.upgradeSecurity")}
          </Button>
        </>
      )}
      <Button variant="action" disabled={off || bulk.rollout === null || hubFirst} title={hubFirst ? t("bulk.hubFirst") : undefined} onClick={() => bulk.ask("mesh")}>
        {t("bulk.mesh")}
      </Button>
      {!bulk.aptMissing && (
        <Button variant="action" disabled={aptOff || bulk.rollout === null || hubFirst} title={hubFirst ? t("bulk.hubFirst") : t("bulk.updateAllHint")} onClick={() => bulk.ask("everything")}>
          {t("bulk.updateAll")}
        </Button>
      )}
      {hubFirst && (
        <Text tone="muted" role="status">
          {t("bulk.hubFirst")}
        </Text>
      )}
    </>
  );
}

export function BulkStatus({ bulk }: { bulk: Bulk }) {
  const t = useT();
  const { job } = bulk;
  if (!job && !bulk.error && !bulk.running) return null;
  const reason = (s: Skip) => t(`bulk.reason.${s.reason}` as MessageKey, { version: s.version ?? "" });
  const results = job && bulk.finished ? resultsOf(job, bulk, t) : null;
  const skipped = job ? [...job.skipped, ...(results?.notTried ?? [])] : [];
  const taken = job ? new Set([...job.ids, ...job.meshIds]).size : 0;
  const failed = results?.failed ?? [];
  const state = bulk.finished ? finalState(job, bulk) : "running";
  return (
    <div className="bulk-status" role="group" aria-label={t("bulk.status")}>
      {bulk.error && <Notice kind="error">{bulk.error}</Notice>}
      {job && (
        <>
          <Notice kind={failed.length > 0 || state === "failed" ? "error" : "success"}>
            <strong>{t(ACTION_LABEL[job.action])}</strong>: {job.nothing ? t("bulk.nothing") : state === "running" ? t("bulk.running") : t(`updates.apt.run.${state}` as MessageKey)}
          </Notice>
          {bulk.finished && !job.nothing && (
            <p>{t("bulk.summary", { ok: results?.ok ?? 0, total: taken + job.skipped.length, failed: failed.length, skipped: skipped.length })}</p>
          )}
          {job.notStarted && <Notice kind="error">{t("bulk.notStarted")}</Notice>}
          {bulk.finished && failed.length > 0 && (
            <ul aria-label={t("bulk.failedLabel")}>
              {failed.map((f) => (
                <li key={f.id}>{f.message ? t("bulk.failedRow", { name: f.name, message: f.message }) : t("bulk.failedRowNoMessage", { name: f.name })}</li>
              ))}
            </ul>
          )}
          {skipped.length > 0 && (
            <>
              <Text as="p" tone="muted">{t("bulk.skippedIntro", { count: skipped.length })}</Text>
              <ul aria-label={t("bulk.skippedLabel")}>
                {skipped.map((s) => (
                  <li key={s.id}>{t("bulk.skippedRow", { name: s.name, reason: reason(s) })}</li>
                ))}
              </ul>
            </>
          )}
        </>
      )}
      <Row actions as="p">
        {bulk.running && (
          <Button disabled={bulk.busy} onClick={bulk.stop}>
            {t("bulk.stop")}
          </Button>
        )}
        {bulk.finished && <Button onClick={bulk.dismiss}>{t("bulk.dismiss")}</Button>}
      </Row>
    </div>
  );
}

type Tr = ReturnType<typeof useT>;

function resultsOf(job: Job, bulk: Bulk, t: Tr) {
  const failed: { id: string; name: string; message: string }[] = [];
  const notTried: Skip[] = [];
  let ok = 0;
  for (const id of new Set([...job.ids, ...job.meshIds])) {
    const name = job.names[id] ?? id;
    const a = job.ids.includes(id) ? bulk.tiedApt?.servers.find((s) => s.id === id) : undefined;
    const m = job.meshIds.includes(id) ? bulk.tiedMesh?.agents.find((s) => s.id === id) : undefined;
    if (a?.status === "failed") failed.push({ id, name, message: runMessage(t, a) ?? "" });
    else if (m?.status === "failed") failed.push({ id, name, message: rolloutMessageText(t, m) ?? "" });
    else if ((!job.ids.includes(id) || a?.status === "done") && (!job.meshIds.includes(id) || m?.status === "updated")) ok++;
    else notTried.push({ id, name, reason: "notTried" });
  }
  return { ok, failed, notTried };
}

const finalState = (job: Job | null, bulk: Bulk): "done" | "failed" | "stopped" => {
  const states = [bulk.tiedApt?.state, bulk.tiedMesh?.state].filter((s) => s && s !== "running" && s !== "idle");
  if (states.includes("failed") || (job?.notStarted && !states.includes("stopped"))) return "failed";
  return states.includes("stopped") ? "stopped" : "done";
};

export function NodeProgressBar({ progress }: { progress: NodeProgress }) {
  return <ProgressBar label={progress.label} text={progress.text} percent={progress.percent} tone={progress.tone} message={progress.message} />;
}
