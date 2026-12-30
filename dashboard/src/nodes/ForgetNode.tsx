import { useState, type FormEvent } from "react";
import { displayName } from "../AgentList";
import { forgetAgent, type Agent } from "../api";
import { Dialog, Field, Input, Text } from "../components";
import { useT } from "../i18n";
import { errorMessage } from "../useApiList";

// ForgetNode asks to forget a revoked server (#652): the name typed, as for a
// shut down, and then the password (the step-up dialog opens when the hub
// answers reauth_required). The hub checks both and does not take the
// dashboard's word.
export function ForgetNode({ agent, onClose, onDone }: { agent: Agent; onClose: () => void; onDone: () => void }) {
  const t = useT();
  const name = displayName(agent);
  const [typed, setTyped] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const ready = typed.trim().toLowerCase() === name.toLowerCase();

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!ready) return;
    setError("");
    setBusy(true);
    try {
      await forgetAgent(agent.id, typed);
      onDone();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      title={t("servers.server.forgetTitle", { name })}
      description={t("servers.server.forgetNote")}
      role="alertdialog"
      zIndex={95}
      danger="solid"
      onClose={onClose}
      onSubmit={(e) => void submit(e)}
      busy={busy}
      error={error}
      cancelLabel={t("ui.cancel")}
      submitLabel={t("servers.server.forgetYes")}
      submitDisabled={!ready}
      focusCancel
    >
      <Field label={t("servers.server.forgetTypeName", { name })} labelCase="preserve">
        <Input value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" autoFocus />
      </Field>
      <Text as="p" tone="muted">{t("servers.server.forgetBody")}</Text>
    </Dialog>
  );
}
