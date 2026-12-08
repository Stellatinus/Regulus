import { useEffect, useState } from "react";
import { displayName } from "./AgentList";
import { disableRemoteAgents, fetchAgentListener, type AgentListener } from "./api";
import { useT } from "./i18n";
import { useRoster } from "./LiveProvider";
import { useCan } from "./session";
import { ConfirmButton } from "./components";
import { errorMessage } from "./useApiList";

// RemoteAgentsSettings is the card of Settings, Network and core, that says
// whether remote agents are on and, for someone with servers.manage, turns
// them off (#459, moved here from the Nodes page by #713). Turning them on is
// on the Nodes page, where the token is made.
export function RemoteAgentsSettings() {
  const t = useT();
  const canManage = useCan("servers.manage");
  // undefined while loading; null when the hub does not say (an older hub).
  const [listener, setListener] = useState<AgentListener | null | undefined>(undefined);
  useEffect(() => {
    let live = true;
    fetchAgentListener().then(
      (l) => live && setListener(l),
      () => live && setListener(null),
    );
    return () => {
      live = false;
    };
  }, []);
  if (!listener) return null;
  if (!listener.enabled) {
    return (
      <div className="settings-card">
        <div className="settings-card-title">{t("servers.remoteOff.title")}</div>
        <p className="settings-card-desc">{t("settings.remoteAgents.offNote")}</p>
      </div>
    );
  }
  return <RemoteAgentsOn listener={listener} canManage={canManage} onDisabled={setListener} />;
}

const DEFAULT_AGENT_PORT = 8443;

// RemoteAgentsOn says remote agents are on and offers to turn them off,
// asking first and naming the servers that are connected and will be
// disconnected. It does not offer it when the configuration sets agent_listen,
// nor to someone who may not manage servers.
function RemoteAgentsOn({ listener, canManage, onDisabled }: { listener: AgentListener; canManage: boolean; onDisabled: (l: AgentListener) => void }) {
  const t = useT();
  const roster = useRoster().filter((a) => a.id !== "local");
  const [error, setError] = useState("");
  const turnOff = async () => {
    setError("");
    try {
      onDisabled(await disableRemoteAgents());
    } catch (err) {
      setError(errorMessage(err));
    }
  };
  const servers = roster.map(displayName).join(", ");
  return (
    <div className="settings-card">
      <div className="settings-card-title">{t("servers.remoteOn.title")}</div>
      <p className="settings-card-desc">{t("servers.remoteOn.intro", { port: listener.port ?? DEFAULT_AGENT_PORT })}</p>
      {listener.source === "config" ? (
        <p className="hint">{t("servers.remoteOn.inConfig")}</p>
      ) : canManage ? (
        <ConfirmButton
          label={t("servers.remoteOn.turnOff")}
          message={roster.length > 0 ? t("servers.remoteOn.confirm", { servers }) : t("servers.remoteOn.confirmNone")}
          confirmLabel={t("servers.remoteOn.yes")}
          onConfirm={() => void turnOff()}
        />
      ) : null}
      {error && <p role="alert">{error}</p>}
    </div>
  );
}
