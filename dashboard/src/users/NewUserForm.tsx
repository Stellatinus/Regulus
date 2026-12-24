import { useState, type FormEvent } from "react";
import { createUser, type PasswordReset, type Role, type RoleInfo } from "../api";
import { useT } from "../i18n";
import { Button, CopyButton, Dialog, Field, Input, Select, Card, Row } from "../components";
import { errorMessage } from "../useApiList";
import { roleOptions } from "./UserTable";
import { formatDateTime } from "../time";

// ResetLink shows the link of a password reset once, for the admin to hand to
// the user.
export function ResetLink({ reset, onClose }: { reset: PasswordReset; onClose: () => void }) {
  const t = useT();
  const link = `${window.location.origin}${window.location.pathname}#/reset/${reset.token}`;

  return (
    <Card variant="panel" role="status" aria-label={t("users.resetLink.label", { name: reset.username })} title={t("users.resetLink.label", { name: reset.username })}>
      <p>{t("users.resetLink.text", { name: reset.username, expires: formatDateTime(reset.expires_at) })}</p>
      <Input readOnly value={link} aria-label={t("users.resetLink.input")} onFocus={(e) => e.target.select()} />
      <Row actions as="p">
        <CopyButton text={link} label={t("users.resetLink.copy")} copiedLabel={t("users.resetLink.copied")} />
        <Button onClick={onClose}>
          {t("users.resetLink.done")}
        </Button>
      </Row>
    </Card>
  );
}

export function NewUserForm({ roles, onCreated, onCancel }: { roles: RoleInfo[]; onCreated: () => void; onCancel: () => void }) {
  const t = useT();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState<Role>("viewer");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      await createUser(username.trim(), password, role);
      onCreated();
    } catch (err) {
      setError(errorMessage(err));
      setBusy(false);
    }
  };

  return (
    <Dialog title={t("users.add.title")} onClose={onCancel} onSubmit={(e) => void submit(e)} busy={busy} error={error} cancelLabel={t("ui.cancel")} submitLabel={t("users.add.submit")}>
      <Field label={t("users.add.username")} required>
        <Input value={username} onChange={(e) => { setUsername(e.target.value); setError(""); }} autoComplete="off" />
      </Field>
      <Field label={t("users.add.password")} required>
        <Input type="password" value={password} onChange={(e) => { setPassword(e.target.value); setError(""); }} autoComplete="new-password" minLength={10} />
      </Field>
      <Field label={t("users.add.role")}>
        <Select value={role} onChange={(e) => { setRole(e.target.value as Role); setError(""); }} options={roleOptions(roles, "viewer")} />
      </Field>
    </Dialog>
  );
}
