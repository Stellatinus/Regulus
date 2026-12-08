import { useEffect, useState, type FormEvent } from "react";
import { displayName } from "./AgentList";
import { fetchNodePower, restartNode, shutDownNode, type Agent, type NodePower } from "./api";
import { useT } from "./i18n";
import { Layer } from "./components";
import { errorMessage } from "./useApiList";

type Action = "restart" | "shutdown";

// PowerButtons are the Restart and Shut down buttons of the node window (#705),
// between the pencil and the X. A node that is not connected gets none: nothing
// could receive the command (docs/node-power.md). A connected node that cannot
// take them (no helper, an old agent) gets them disabled, with the reason.
export function PowerButtons({ agent, onChanged }: { agent: Agent; onChanged: () => void }) {
  const t = useT();
  const [power, setPower] = useState<NodePower | null>(null);
  const [asking, setAsking] = useState<Action | null>(null);
  const connected = agent.status === "connected";

  useEffect(() => {
    if (!connected) return;
    const c = new AbortController();
    fetchNodePower(agent.id, c.signal).then(setPower, () => setPower(null));
    return () => c.abort();
  }, [agent.id, connected, agent.power_state]);

  if (!connected) return null;
  const available = power?.available === true;
  const why = !available && power?.reason ? t(`nodes.power.reason.${power.reason}` as never) : "";
  return (
    <>
      <button
        type="button"
        className="node-power node-power-restart"
        aria-label={t("nodes.power.restart")}
        title={why || t("nodes.power.restart")}
        disabled={!available}
        onClick={() => setAsking("restart")}
      >
        <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
          <path d="M16 10a6 6 0 1 1-1.8-4.3M16 3.5v3.2h-3.2" />
        </svg>
      </button>
      <button
        type="button"
        className="node-power node-power-shutdown"
        aria-label={t("nodes.power.shutdown")}
        title={why || t("nodes.power.shutdown")}
        disabled={!available}
        onClick={() => setAsking("shutdown")}
      >
        <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
          <path d="M10 3v7M5.6 5.6a6 6 0 1 0 8.8 0" />
        </svg>
      </button>
      {asking && (
        <PowerDialog
          agent={agent}
          action={asking}
          isHub={power?.is_hub === true || agent.id === "local"}
          onClose={() => setAsking(null)}
          onDone={() => {
            setAsking(null);
            onChanged();
          }}
        />
      )}
    </>
  );
}

// PowerDialog asks for the confirmation. A shut down needs the node's name
// typed; the hub's own server needs a second confirmation, because the
// dashboard goes away with it. The password is asked by the step-up dialog
// when the hub answers reauth_required.
function PowerDialog({ agent, action, isHub, onClose, onDone }: { agent: Agent; action: Action; isHub: boolean; onClose: () => void; onDone: () => void }) {
  const t = useT();
  const name = displayName(agent);
  const [typed, setTyped] = useState("");
  const [hubOk, setHubOk] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const shutdown = action === "shutdown";
  const ready = (!shutdown || typed === name) && (!isHub || hubOk);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!ready) return;
    setError("");
    setBusy(true);
    try {
      if (shutdown) await shutDownNode(agent.id, typed, hubOk);
      else await restartNode(agent.id, hubOk);
      onDone();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Layer>
      <div
        className="node-backdrop edit-backdrop"
        style={{ zIndex: 95 }}
        onMouseDown={(e) => {
          if (e.target === e.currentTarget) onClose();
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape") onClose();
        }}
      >
        <form className="edit-dialog" role="alertdialog" aria-modal="true" aria-labelledby="power-heading" onSubmit={(e) => void submit(e)}>
          <h3 id="power-heading">{t(shutdown ? "nodes.power.shutdownTitle" : "nodes.power.restartTitle", { name })}</h3>
          <p>{t(shutdown ? "nodes.power.shutdownBody" : "nodes.power.restartBody")}</p>
          {shutdown && (
            <label>
              {t("nodes.power.typeName", { name })}
              <input value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" autoFocus />
            </label>
          )}
          {isHub && (
            <label className="check-row">
              <input type="checkbox" checked={hubOk} onChange={(e) => setHubOk(e.target.checked)} />
              <span>{t("nodes.power.hubWarning")}</span>
            </label>
          )}
          <p className="muted">{t("nodes.power.password")}</p>
          {error && <p role="alert">{error}</p>}
          <div className="dialog-actions">
            <button type="button" onClick={onClose}>
              {t("ui.cancel")}
            </button>
            <button type="submit" className={shutdown ? "power-confirm-shutdown" : "power-confirm-restart"} disabled={!ready || busy}>
              {t(shutdown ? "nodes.power.shutdownYes" : "nodes.power.restartYes")}
            </button>
          </div>
        </form>
      </div>
    </Layer>
  );
}
