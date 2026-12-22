import { useState } from "react";
import { apiErrorText, beginPasskeyLogin, finishPasskeyLogin, isPending, login, type LoginResult } from "../api";
import { Button, Field, Hint, Input, Notice } from "../components";
import { useT } from "../i18n";
import { getPasskey, PasskeyUnsupportedError } from "../passkeys";
import { CodeForm } from "./CodeForm";
import { useSubmit } from "./useSubmit";

export function LoginForm({ onDone, passkeys }: { onDone: (result: LoginResult) => void; passkeys: boolean }) {
  const t = useT();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  // Set once the password was right and the account asks for a code.
  const [pending, setPending] = useState<string | null>(null);
  const [passkeyError, setPasskeyError] = useState<string | null>(null);
  const [passkeyBusy, setPasskeyBusy] = useState(false);

  // withPasskey signs in with a discoverable credential: no username is typed.
  const withPasskey = async () => {
    setPasskeyError(null);
    setPasskeyBusy(true);
    try {
      const { ceremony, public_key } = await beginPasskeyLogin();
      const credential = await getPasskey(public_key);
      onDone(await finishPasskeyLogin(ceremony, credential));
    } catch (err) {
      setPasskeyError(err instanceof PasskeyUnsupportedError ? t("auth.passkey.unsupported") : apiErrorText(t, err));
    } finally {
      setPasskeyBusy(false);
    }
  };
  const { error, busy, submit } = useSubmit(
    "login",
    () => login(username, password),
    (result) => {
      if (isPending(result)) setPending(result.pending_token);
      else onDone(result);
    },
  );

  if (pending) {
    return <CodeForm pending={pending} onDone={onDone} onBack={() => setPending(null)} />;
  }
  return (
    <form onSubmit={submit} aria-labelledby="login-heading">
      <h2 id="login-heading">{t("auth.login.title")}</h2>
      <Field label={t("auth.login.username")} required>
        <Input value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="username" />
      </Field>
      <Field label={t("auth.login.password")} required>
        <Input
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="current-password"
        />
      </Field>
      {error && <Notice kind="error">{error}</Notice>}
      {passkeyError && <Notice kind="error">{passkeyError}</Notice>}
      <Button type="submit" disabled={busy}>
        {t("auth.login.submit")}
      </Button>
      {passkeys && (
        <>
          <Hint>{t("auth.passkey.or")}</Hint>
          <Button type="button" busy={passkeyBusy} onClick={() => void withPasskey()}>
            {t("auth.passkey.signIn")}
          </Button>
        </>
      )}
      <Hint>{t("auth.login.forgot")}</Hint>
    </form>
  );
}
