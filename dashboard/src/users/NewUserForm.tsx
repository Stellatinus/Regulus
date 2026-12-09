import { useState, type FormEvent } from "react";
import { createUser, type PasswordReset, type Role, type RoleInfo } from "../api";
import { useT } from "../i18n";
import { Button, CopyButton, Notice, Field, Input, Select } from "../components";
import { errorMessage } from "../useApiList";
import { RoleOptions } from "./UserTable";

// ResetLink shows the link of a password reset once, for the admin to hand to
// the user.
export function ResetLink({ reset, onClose }: { reset: PasswordReset; onClose: () => void }) {
  const t = useT();
  const link = `${window.location.origin}${window.location.pathname}#/reset/${reset.token}`;

  return (
    <div className="panel" role="status" aria-label={t("users.resetLink.label", { name: reset.username })}>
      <h3>{t("users.resetLink.label", { name: reset.username })}</h3>
      <p>{t("users.resetLink.text", { name: reset.username, expires: new Date(reset.expires_at).toLocaleString() })}</p>
      <Input readOnly value={link} aria-label={t("users.resetLink.input")} onFocus={(e) => e.target.select()} />
      <p className="row-actions">
        <CopyButton text={link} label={t("users.resetLink.copy")} copiedLabel={t("users.resetLink.copied")} />
        <Button onClick={onClose}>
          {t("users.resetLink.done")}
        </Button>
      </p>
    </div>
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
    <form onSubmit={(e) => void submit(e)}>
      <h3 id="new-user-title">{t("users.add.title")}</h3>
      <Field label={t("users.add.username")} required>
        <Input value={username} onChange={(e) => { setUsername(e.target.value); setError(""); }} autoComplete="off" />
      </Field>
      <Field label={t("users.add.password")} required>
        <Input type="password" value={password} onChange={(e) => { setPassword(e.target.value); setError(""); }} autoComplete="new-password" minLength={10} />
      </Field>
      <Field label={t("users.add.role")}>
        <Select value={role} onChange={(e) => { setRole(e.target.value as Role); setError(""); }}>
          <RoleOptions roles={roles} current="viewer" />
        </Select>
      </Field>
      {error && <Notice kind="error">{error}</Notice>}
      <div className="dialog-actions">
        <Button onClick={onCancel}>
          {t("ui.cancel")}
        </Button>
        <Button type="submit" disabled={busy}>
          {t("users.add.submit")}
        </Button>
      </div>
    </form>
  );
}
