import { useEffect, useRef, useState } from "react";
import { useAgentsPolling, useSharedAgents, type AgentsValue } from "../agents";
import { NodesView } from "./NodesView";
import { ServerPage } from "./ServerPage";
import { useRoute } from "../route";
import { enableRemoteAgents, fetchAgentListener, type AgentListener } from "../api";
import { useT } from "../i18n";
import { useRoster } from "../LiveProvider";
import { useCan } from "../session";
import { Button, Notice, Field, Input } from "../components";
import { errorMessage } from "../useApiList";
import { AddServer } from "./AddServer";

// ServersPage is the Nodes page: the servers as cards, a list or the map of the
// mesh, and for those who may manage servers a way to add new ones. A server
// opens in a window over the page (the address #/servers/<id>). While remote
// agents are off it says so first, and lets those who may manage servers turn
// them on, instead of offering a token that cannot work.
export function ServersPage() {
  const shared = useSharedAgents();
  return shared ? <Servers agents={shared} /> : <StandaloneServers />;
}

// StandaloneServers reads the list itself, for a page shown outside the shell.
function StandaloneServers() {
  return <Servers agents={useAgentsPolling()} />;
}

function Servers({ agents }: { agents: AgentsValue }) {
  const t = useT();
  const canManage = useCan("servers.manage");
  const route = useRoute();
  const { reload } = agents;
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
  const off = listener != null && !listener.enabled;
  // The list is read again when a server connects or leaves, so a server that
  // just enrolled shows up without waiting for the next refresh (#426).
  const connected = useRoster()
    .map((a) => a.id)
    .join(",");
  const lastConnected = useRef(connected);
  useEffect(() => {
    if (lastConnected.current === connected) return;
    lastConnected.current = connected;
    reload();
  }, [connected, reload]);
  // "Add a server" is needed rarely: it is closed until the + button of the
  // control bar opens it (#428).
  const [adding, setAdding] = useState(false);
  const canAdd = canManage && listener !== undefined && !off;
  const state = agents.state;
  return (
    <section aria-labelledby="agents-heading">
      <h2 id="agents-heading" className="visually-hidden">
        {t("nodes.title")}
      </h2>
      {state.kind === "loading" && <p>{t("servers.loading")}</p>}
      {state.kind === "error" && <Notice kind="error">{t("servers.list.loadError", { message: state.message })}</Notice>}
      {state.kind === "ready" && (
        <NodesView
          agents={state.agents}
          actions={canAdd ? <AddButton open={adding} onToggle={() => setAdding((v) => !v)} /> : undefined}
          belowControls={canAdd && adding ? <AddServer onAdded={reload} onClose={() => setAdding(false)} /> : undefined}
        />
      )}
      {off && <RemoteAgentsOff listener={listener} canManage={canManage} onEnabled={setListener} />}
      {route === "/server" && <ServerPage />}
    </section>
  );
}

// AddButton is the + in the control bar. It has an accessible name and a
// tooltip, and says whether the panel it controls is open.
function AddButton({ open, onToggle }: { open: boolean; onToggle: () => void }) {
  const t = useT();
  return (
    <Button
      className="icon-btn"
      aria-label={t("servers.add.title")}
      title={t("servers.add.title")}
      aria-expanded={open}
      aria-controls="add-server-panel"
      onClick={onToggle}
    >
      <span aria-hidden="true">{open ? "−" : "+"}</span>
    </Button>
  );
}

const DEFAULT_AGENT_PORT = 8443;

function RemoteAgentsOff({
  listener,
  canManage,
  onEnabled,
}: {
  listener: AgentListener;
  canManage: boolean;
  onEnabled: (l: AgentListener) => void;
}) {
  const t = useT();
  const [port, setPort] = useState(String(DEFAULT_AGENT_PORT));
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const n = Number(port);
  const valid = Number.isInteger(n) && n >= 1024 && n <= 65535;

  const turnOn = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      onEnabled(await enableRemoteAgents(n));
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="panel" aria-labelledby="remote-agents-heading">
      <h3 id="remote-agents-heading">{t("servers.remoteOff.title")}</h3>
      <p>{t("servers.remoteOff.intro")}</p>
      {canManage && listener.editable ? (
        <form onSubmit={(e) => void turnOn(e)}>
          <Field label={t("servers.remoteOff.portLabel")}>
            <Input value={port} onChange={(e) => setPort(e.target.value.trim())} inputMode="numeric" autoComplete="off" />
          </Field>
          {!valid && <p className="muted">{t("servers.remoteOff.portHint")}</p>}
          {error && <Notice kind="error">{error}</Notice>}
          <Button type="submit" disabled={busy || !valid}>
            {t("servers.remoteOff.turnOn")}
          </Button>
          <p className="muted">{t("servers.remoteOff.turnOnNote")}</p>
        </form>
      ) : (
        <p className="muted">{t("servers.remoteOff.askAdmin")}</p>
      )}
    </section>
  );
}
