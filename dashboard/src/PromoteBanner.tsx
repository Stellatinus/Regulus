import { useState } from "react";
import {
  approvePromotion,
  cancelPromotion,
  type PendingPromotionView,
} from "./api";
import {
  Button,
  Checkbox,
  Dialog,
  Field,
  Input,
  Notice,
  Row,
  Select,
  Stack,
  Text,
} from "./components";
import { useT } from "./i18n";

export interface PromoteBannerProps {
  pending: PendingPromotionView;
  canPromote: boolean;
  onChanged: () => void;
}

export function PromoteBanner({ pending, canPromote, onChanged }: PromoteBannerProps) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [token, setToken] = useState("");
  const [target, setTarget] = useState<"hub-redundant" | "hub">("hub-redundant");
  const [transferData, setTransferData] = useState(true);
  const [oldHubRole, setOldHubRole] = useState<"hub-redundant" | "agent">("hub-redundant");
  const [confirmName, setConfirmName] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  if (!canPromote) {
    return null;
  }

  async function handleApprove() {
    setBusy(true);
    setErr(null);
    try {
      await approvePromotion({
        agent_id: pending.agent_id,
        token: pending.requires_token ? token : undefined,
        target,
        transfer_data: target === "hub" ? transferData : undefined,
        old_hub_role: target === "hub" ? oldHubRole : undefined,
        confirm_name: confirmName,
      });
      setOpen(false);
      onChanged();
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  async function handleCancel() {
    setBusy(true);
    setErr(null);
    try {
      await cancelPromotion(pending.agent_id);
      onChanged();
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <Notice box kind="info">
        <Row gap={2} align="center" justify="between" wrap>
          <Text>{t("servers.promote.banner", { name: pending.agent_name, expires: pending.expires_at })}</Text>
          <Row gap={2}>
            <Button variant="primary" size="short" onClick={() => setOpen(true)} disabled={busy}>
              {t("servers.promote.review")}
            </Button>
            <Button variant="default" size="short" onClick={handleCancel} disabled={busy}>
              {t("servers.promote.cancel")}
            </Button>
          </Row>
        </Row>
      </Notice>

      {open && (
        <Dialog
          onClose={() => setOpen(false)}
          title={t("servers.promote.title", { name: pending.agent_name })}
          onConfirm={handleApprove}
          submitLabel={t("servers.promote.approve")}
          cancelLabel={t("servers.dashboard.cancel")}
          submitDisabled={confirmName.trim() !== pending.agent_name}
          busy={busy}
          error={err}
        >
          <Stack gap={3}>
            {pending.autonomous ? (
              <Text tone="muted">{t("servers.promote.autonomous")}</Text>
            ) : (
              <Field label={t("servers.promote.token")}>
                <Input
                  type="password"
                  value={token}
                  onChange={(e) => setToken(e.target.value)}
                  autoComplete="off"
                />
              </Field>
            )}
            <Field label={t("servers.promote.target")}>
              <Select
                value={target}
                onChange={(e) => setTarget(e.target.value as "hub-redundant" | "hub")}
                options={[
                  { value: "hub-redundant", label: t("servers.promote.targetRedundant") },
                  { value: "hub", label: t("servers.promote.targetActive") },
                ]}
              />
            </Field>
            {target === "hub" && (
              <>
                <Checkbox
                  checked={transferData}
                  onChange={(e) => setTransferData(e.target.checked)}
                  label={t("servers.promote.transferData")}
                />
                <Field label={t("servers.promote.oldHubRole")}>
                  <Select
                    value={oldHubRole}
                    onChange={(e) => setOldHubRole(e.target.value as "hub-redundant" | "agent")}
                    options={[
                      { value: "hub-redundant", label: t("servers.promote.targetRedundant") },
                      { value: "agent", label: "Agent" },
                    ]}
                  />
                </Field>
              </>
            )}
            <Field label={t("servers.promote.confirmName", { name: pending.agent_name })} labelCase="preserve">
              <Input
                value={confirmName}
                onChange={(e) => setConfirmName(e.target.value)}
                placeholder={pending.agent_name}
              />
            </Field>
          </Stack>
        </Dialog>
      )}
    </>
  );
}
