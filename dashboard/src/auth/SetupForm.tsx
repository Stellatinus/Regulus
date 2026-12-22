import { useState, type FormEvent } from "react";
import { setupAdmin, type LoginResult } from "../api";
import { Button, Field, Input, Notice } from "../components";
import { useT } from "../i18n";
import { useSubmit } from "./useSubmit";

export function SetupForm({ onDone }: { onDone: (result: LoginResult) => void }) {
  const t = useT();
  const [token, setToken] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [mismatch, setMismatch] = useState(false);
  const { error, busy, submit } = useSubmit("setup", () => setupAdmin(token.trim(), username, password), onDone);

  const onSubmit = (e: FormEvent) => {
    if (password !== confirm) {
      e.preventDefault();
      setMismatch(true);
      return;
    }
    setMismatch(false);
    submit(e);
  };

  return (
    <form onSubmit={onSubmit} aria-labelledby="setup-heading">
      <h2 id="setup-heading">{t("auth.setup.title")}</h2>
      <p>{t("auth.setup.intro")}</p>
      <Field label={t("auth.setup.token")} required>
        <Input value={token} onChange={(e) => setToken(e.target.value)} autoComplete="off" />
      </Field>
      <Field label={t("auth.setup.username")} required>
        <Input value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="username" />
      </Field>
      <Field label={t("auth.setup.password")} required>
        <Input
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="new-password"
          minLength={10}
        />
      </Field>
      <Field label={t("auth.setup.repeat")} required>
        <Input
          type="password"
          value={confirm}
          onChange={(e) => setConfirm(e.target.value)}
          autoComplete="new-password"
        />
      </Field>
      {mismatch && <Notice kind="error">{t("auth.passwordsMismatch")}</Notice>}
      {error && <Notice kind="error">{error}</Notice>}
      <Button type="submit" disabled={busy}>
        {t("auth.setup.submit")}
      </Button>
    </form>
  );
}
