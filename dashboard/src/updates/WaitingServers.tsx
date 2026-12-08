import { type RolloutAgent } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Notice } from "../components";

export const AGENT_STATUS: Record<RolloutAgent["status"], MessageKey> = {
  pending: "updates.agent.pending",
  offered: "updates.agent.offered",
  installing: "updates.agent.installing",
  updated: "updates.agent.updated",
  failed: "updates.agent.failed",
  skipped: "updates.agent.skipped",
  unknown: "updates.agent.unknown",
};

// WaitingServers names the servers that run an older version than the hub but
// are not connected: they are offered for an update once they connect (#531).
export function WaitingServers({ waiting }: { waiting: RolloutAgent[] }) {
  const t = useT();
  return (
    <>
      <Notice kind="success">
        {waiting.length === 1
          ? t("updates.rollout.waitingOne")
          : t("updates.rollout.waitingMany", { count: waiting.length })}
      </Notice>
      <ul aria-label={t("updates.rollout.waitingLabel")}>
        {waiting.map((a) => (
          <li key={a.id}>
            {t("updates.rollout.runs", {
              name: a.hostname || a.id,
              version: a.from,
            })}
          </li>
        ))}
      </ul>
    </>
  );
}
