import { useState } from "react";
import { displayName } from "../AgentList";
import { renameAgent, revokeAgent, type Agent } from "../api";
import { errorMessage } from "../useApiList";
import { Button, ConfirmButton, Layer, Notice, Field, Input } from "../components";
import { UninstallCommand } from "../UninstallCommand";
import { useT } from "../i18n";
import { NodeIcon, NODE_TYPES, naturalType, savedNodeType, setNodeType, type NodeTypeId } from "../nodeTypes";

// EditNode changes how a node is shown: its name (kept on the hub, for those
// who may manage servers) and its type (a look kept in this browser until the
// hub knows node types, #164). The name of the machine itself does not change.
export function EditNode({ agent, canManage, onClose, onSaved }: { agent: Agent; canManage: boolean; onClose: () => void; onSaved: () => void }) {
  const t = useT();
  const natural = naturalType(agent);
  const fixed = natural === "hub" || natural === "hub-backup";
  const nameEditable = canManage && agent.id !== "local";
  const [name, setName] = useState(agent.name ?? "");
  const [type, setType] = useState<NodeTypeId | "auto">(savedNodeType(agent.id) ?? "auto");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  // Revoking is the one action the old Management section had besides the
  // rename (#515): it is here now, so the pencil is the only place to manage a
  // node. Not for the hub's own server, and not for one already revoked.
  const canRevoke = canManage && agent.id !== "local" && agent.status !== "revoked";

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
      if (!fixed) setNodeType(agent.id, type);
      onSaved();
      onClose();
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
        style={{ zIndex: 90 }}
        onMouseDown={(e) => {
          if (e.target === e.currentTarget) onClose();
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape") onClose();
        }}
      >
        <form className="edit-dialog" role="dialog" aria-modal="true" aria-labelledby="edit-node-heading" onSubmit={(e) => void save(e)}>
          <h3 id="edit-node-heading">{t("nodes.edit.title", { name: displayName(agent) })}</h3>
          <Field label={t("servers.server.nameLabel")}>
            <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={64} placeholder={agent.hostname || agent.id} disabled={!nameEditable} autoFocus />
          </Field>
          <p className="muted" style={{ marginTop: -6 }}>
            {nameEditable ? t("nodes.edit.nameHint") : t("nodes.edit.nameLocked")}
          </p>
          <span className="ws-section-title">{t("nodes.edit.type")}</span>
          {fixed ? (
            <p className="muted">{t("nodes.edit.typeFixed")}</p>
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
              <p className="muted">{t("nodes.edit.typeLocal")}</p>
            </>
          )}
          {canRevoke && (
            <>
              <span className="ws-section-title">{t("nodes.edit.danger")}</span>
              <p className="muted">{t("servers.server.revokeNote")}</p>
              <UninstallCommand />
              <ConfirmButton
                label={t("servers.server.revoke")}
                message={t("servers.server.revokeConfirm", { name: displayName(agent) })}
                confirmLabel={t("servers.server.revokeYes")}
                onConfirm={() => void revoke()}
              />
            </>
          )}
          {error && <Notice kind="error">{error}</Notice>}
          <div className="dialog-actions">
            <Button onClick={onClose}>
              {t("ui.cancel")}
            </Button>
            <Button type="submit" disabled={busy}>
              {t("nodes.edit.save")}
            </Button>
          </div>
        </form>
      </div>
    </Layer>
  );
}
