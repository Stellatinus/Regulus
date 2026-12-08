import { type RolloutAgent } from "../api";
import { rolloutMessageText } from "../hubTexts";
import { useT } from "../i18n";
import { AGENT_STATUS } from "./WaitingServers";

export function AgentRows({
  agents,
  label,
}: {
  agents: RolloutAgent[];
  label: string;
}) {
  const t = useT();
  return (
    <ul aria-label={label}>
      {agents.map((a) => (
        <li key={a.id}>
          {t(
            a.message && (a.status === "failed" || a.status === "unknown")
              ? "updates.agent.rowMessage"
              : "updates.agent.row",
            {
              name: a.hostname || a.id,
              from: a.from,
              status: t(AGENT_STATUS[a.status]),
              message: rolloutMessageText(t, a),
            },
          )}
        </li>
      ))}
    </ul>
  );
}
