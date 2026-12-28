import { useState } from "react";
import { displayName } from "../AgentList";
import { renameAgent, revokeAgent, setAgentNodeType, type Agent } from "../api";
import { errorMessage } from "../useApiList";
import { Button, ConfirmButton, Dialog, Field, Input, Text } from "../components";
import { ForgetNode } from "./ForgetNode";
import { UninstallCommand } from "../UninstallCommand";
import { useT } from "../i18n";
import { NodeIcon, NODE_TYPES, clearLegacyNodeType, legacyNodeTypeProposal, naturalType, type NodeTypeId } from "../nodeTypes";

// EditNode changes how a node is shown: its name and its node type, both
// stored in the hub registry for administrators with servers.manage (#1014, NODE-3).
export function EditNode({ agent, canManage, canForget, onClose, onSaved }: { agent: Agent; canManage: boolean; canForget: boolean; onClose: () => void; onSaved: () => void }) {
  const t = useT();
  const natural = naturalType(agent);
  const fixed = natural === "hub" || natural === "hub-backup";
  const nameEditable = canManage && agent.id !== "local";
  const [name, setName] = useState(agent.name ?? "");
  const initialRegistryType: NodeTypeId | "auto" = agent.node_type && !fixed ? (natural as NodeTypeId) : "auto";
  const legacyProposal = canManage && !fixed && !agent.node_type ? legacyNodeTypeProposal(agent.id) : undefined;
  const [type, setType] = useState<NodeTypeId | "auto">(legacyProposal ?? initialRegistryType);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  // Revoking is the one action the old Management section had besides the
  // rename (#515): it is here now, so the pencil is the only place to manage a
  // node. Not for the hub's own server, and not for one already revoked.
  const canRevoke = canManage && agent.id !== "local" && agent.status !== "revoked";
  // A revoked server stays in the list; it can be forgotten (#652, #1203).
  const canForgetServer = canForget && agent.id !== "local" && agent.status === "revoked";
  const [forgetting, setForgetting] = useState(false);

  const revoke = async () => {
    setError("");
    try {
      await revokeAgent(agent.id);
      onSaved();
      onClose();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      if (nameEditable && name.trim() !== (agent.name ?? "")) await renameAgent(agent.id, name.trim());
      if (canManage && !fixed && (type !== initialRegistryType || legacyProposal !== undefined)) {
        await setAgentNodeType(agent.id, type === "auto" ? "" : type);
        clearLegacyNodeType(agent.id);
      }
      onSaved();
      onClose();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
    <Dialog
      title={t("nodes.edit.title", { name: displayName(agent) })}
      onClose={onClose}
      onSubmit={(e) => void save(e)}
      busy={busy}
      error={error}
      cancelLabel={t("ui.cancel")}
      submitLabel={t("nodes.edit.save")}
    >
          {/* The name is for servers.manage; without it the field is not drawn (UX-3). */}
          {canManage && (
            <>
              <Field label={t("servers.server.nameLabel")}>
                <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={64} placeholder={agent.hostname || agent.id} disabled={!nameEditable} autoFocus />
              </Field>
              <Text as="p" tone="muted" mt={-6}>
                {nameEditable ? t("nodes.edit.nameHint") : t("nodes.edit.nameLocked")}
              </Text>
            </>
          )}
          {canManage && (
            <>
              <span className="ws-section-title">{t("nodes.edit.type")}</span>
              {fixed ? (
                <Text as="p" tone="muted">{t("nodes.edit.typeFixed")}</Text>
              ) : (
                <>
                  <div className="type-grid" role="group" aria-label={t("nodes.edit.type")}>
                    <Button className="type-option" aria-pressed={type === "auto"} onClick={() => setType("auto")}>
                      <span className={`role-icon-box role-${natural}`}>
                        <NodeIcon type={natural} size={20} />
                      </span>
                      <span>{t("nodes.edit.typeAuto")}</span>
                    </Button>
                    {NODE_TYPES.filter((n) => n.id !== "hub" && n.id !== "hub-backup").map((n) => (
                      <Button key={n.id} className="type-option" aria-pressed={type === n.id} onClick={() => setType(n.id)}>
                        <span className={`role-icon-box role-${n.id}`}>
                          <NodeIcon type={n.id} size={20} />
                        </span>
                        <span>{t(n.label)}</span>
                      </Button>
                    ))}
                  </div>
                  <Text as="p" tone="muted">{t(legacyProposal ? "nodes.edit.legacyProposal" : "nodes.edit.typeLocal")}</Text>
                </>
              )}
            </>
          )}
          {canRevoke && (
            <>
              <span className="ws-section-title">{t("nodes.edit.danger")}</span>
              <Text as="p" tone="muted">{t("servers.server.revokeNote")}</Text>
              <UninstallCommand />
              <ConfirmButton
                label={t("servers.server.revoke")}
                message={t("servers.server.revokeConfirm", { name: displayName(agent) })}
                confirmLabel={t("servers.server.revokeYes")}
                onConfirm={() => void revoke()}
              />
            </>
          )}
          {canForgetServer && (
            <>
              <span className="ws-section-title">{t("nodes.edit.dangerForget")}</span>
              <Text as="p" tone="muted">{t("servers.server.forgetNote")}</Text>
              <Button variant="danger" onClick={() => setForgetting(true)}>
                {t("servers.server.forget")}
              </Button>
            </>
          )}
    </Dialog>
    {/* Beside the form, not in it: its own form must not submit this one. */}
    {forgetting && (
      <ForgetNode
        agent={agent}
        onClose={() => setForgetting(false)}
        onDone={() => {
          onSaved();
          onClose();
        }}
      />
    )}
    </>
  );
}
