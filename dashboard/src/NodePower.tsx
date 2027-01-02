import { useEffect, useState, type FormEvent } from "react";
import { displayName } from "./AgentList";
import { fetchNodePower, restartNode, shutDownNode, wakeNode, type Agent, type NodePower } from "./api";
import { useT } from "./i18n";
import { Availability, Button, Dialog, Field, Input, Checkbox, StatusBadge, Text, Notice } from "./components";
import { errorMessage } from "./useApiList";

type Action = "restart" | "shutdown" | "wake";

// PowerButtons are the Restart and Shut down buttons of the node window (#705),
// between the pencil and the X, drawn only for servers.power. A node that
// cannot take them now (not connected, no helper, an old agent) gets them
// disabled with the reason in words (UX-3); a revoked one gets none.
export function PowerButtons({ agent, onChanged }: { agent: Agent; onChanged: () => void }) {
  const t = useT();
  const [power, setPower] = useState<NodePower | null>(null);
  const [asking, setAsking] = useState<Action | null>(null);
  const connected = agent.status === "connected";
  // A server that is off can be switched on (#706).
  const off = agent.power_state === "off" || agent.power_state === "wake_timeout";

  useEffect(() => {
    if (!connected && !off) return;
    const c = new AbortController();
    fetchNodePower(agent.id, c.signal).then(setPower, () => setPower(null));
    return () => c.abort();
  }, [agent.id, connected, off, agent.power_state]);

  if (agent.status === "revoked") return null;
  const available = connected && power?.available === true;
  const reason = !connected ? "offline" : !available ? power?.reason : undefined;
  const why = reason ? t(`nodes.power.reason.${reason}` as never) : "";
  const restartBlocked = connected ? power?.restart_blocked : undefined;
  const restartWhy = restartBlocked ? t(`nodes.power.reason.${restartBlocked}` as never) : why;
  const wake = off ? power?.wake : undefined;
  const wakeWhy = wake && !wake.available ? t(`nodes.power.wakeReason.${wake.reason}` as never) : "";
  // For a server that is off, what matters is whether it can be switched on.
  const shownWhy = wakeWhy || why || (restartBlocked ? restartWhy : "");
  const whyId = `power-why-${agent.id}`;
  return (
    <>
      {shownWhy && <Availability inline state="unavailable" id={whyId} reason={shownWhy} />}
      {connected && power?.reboot_required && (
        <StatusBadge variant="pill" tone="warn" title={t("nodes.power.rebootRequiredHint")}>
          {t("nodes.power.rebootRequired")}
        </StatusBadge>
      )}
      <Button
        shape="round"
        tone="amber"
        className="node-power node-power-restart"
        aria-label={t("nodes.power.restart")}
        title={restartWhy || t("nodes.power.restart")}
        aria-describedby={restartWhy ? whyId : undefined}
        disabled={!available || !!restartBlocked}
        onClick={() => setAsking("restart")}
      >
        <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
          <path d="M16 10a6 6 0 1 1-1.8-4.3M16 3.5v3.2h-3.2" />
        </svg>
      </Button>
      <Button
        shape="round"
        tone="red"
        className="node-power node-power-shutdown"
        aria-label={t("nodes.power.shutdown")}
        title={why || t("nodes.power.shutdown")}
        aria-describedby={why ? whyId : undefined}
        disabled={!available}
        onClick={() => setAsking("shutdown")}
      >
        <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
          <path d="M10 3v7M5.6 5.6a6 6 0 1 0 8.8 0" />
        </svg>
      </Button>
      {off && (
        <Button
          className="node-power-wake"
          title={wakeWhy || t("nodes.power.wake")}
          aria-describedby={wakeWhy ? whyId : undefined}
          disabled={wake?.available !== true}
          onClick={() => setAsking("wake")}
        >
          {t("nodes.power.wake")}
        </Button>
      )}
      {asking && (
        <PowerDialog
          agent={agent}
          action={asking}
          power={power}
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
function PowerDialog({ agent, action, power, isHub, onClose, onDone }: { agent: Agent; action: Action; power: NodePower | null; isHub: boolean; onClose: () => void; onDone: () => void }) {
  const t = useT();
  const name = displayName(agent);
  const [typed, setTyped] = useState("");
  const [hubOk, setHubOk] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const shutdown = action === "shutdown";
  const wake = action === "wake";
  const ready = wake || ((!shutdown || typed.trim().toLowerCase() === name.trim().toLowerCase()) && (!isHub || hubOk));

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!ready) return;
    setError("");
    setBusy(true);
    try {
      if (wake) await wakeNode(agent.id);
      else if (shutdown) await shutDownNode(agent.id, typed, hubOk);
      else await restartNode(agent.id, hubOk);
      onDone();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      title={t(wake ? "nodes.power.wakeTitle" : shutdown ? "nodes.power.shutdownTitle" : "nodes.power.restartTitle", { name })}
      description={t(wake ? "nodes.power.wakeBody" : shutdown ? "nodes.power.shutdownBody" : "nodes.power.restartBody")}
      role="alertdialog"
      zIndex={95}
      onClose={onClose}
      onSubmit={(e) => void submit(e)}
      busy={busy}
      error={error}
      cancelLabel={t("ui.cancel")}
      submitClassName={wake ? "power-confirm-wake" : shutdown ? "power-confirm-shutdown" : "power-confirm-restart"}
      submitLabel={t(wake ? "nodes.power.wakeYes" : shutdown ? "nodes.power.shutdownYes" : "nodes.power.restartYes")}
      submitDisabled={!ready}
    >
          {!wake && power?.reboot_required && (
            <Notice kind="warn" look="note">
              {t("nodes.power.rebootRequiredBody")}
            </Notice>
          )}
          {!wake && power?.window && !power.window.open && (
            <Notice kind="warn" look="note">
              {t("nodes.power.outsideWindow", { start: power.window.start, end: power.window.end })}
            </Notice>
          )}
          {wake ? null : power?.apps_reported ? (
            (power.apps?.length ?? 0) > 0 ? (
              <div>
                <p>{t("nodes.power.appsStop")}</p>
                <ul className="node-power-apps">
                  {(power.apps ?? []).map((a) => (
                    <li key={a.id}>{a.title || a.id}</li>
                  ))}
                </ul>
              </div>
            ) : (
              <Text as="p" tone="muted">{t("nodes.power.noApps")}</Text>
            )
          ) : (
            <Text as="p" tone="muted">{t("nodes.power.appsNotReported")}</Text>
          )}
          {!wake && isHub && <Text as="p" tone="muted">{t("nodes.power.hubLast")}</Text>}
          {shutdown && (
            <Field label={t("nodes.power.typeName", { name })} labelCase="preserve">
              <Input value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" autoFocus />
            </Field>
          )}
          {!wake && isHub && (
            <Checkbox labelClassName="check-row" checked={hubOk} onChange={(e) => setHubOk(e.target.checked)} label={<><span>{t("nodes.power.hubWarning")}</span></>} />
          )}
          <Text as="p" tone="muted">{t("nodes.power.password")}</Text>
    </Dialog>
  );
}
