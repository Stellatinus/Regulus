import { useState } from "react";
import { loginTwoFactor, type LoginResult } from "../api";
import { Button, Field, Hint, Input, Notice, Row } from "../components";
import { useT } from "../i18n";
import { useSubmit } from "./useSubmit";

// CodeForm is the second step of a login: the code of the authenticator app,
// or a recovery code.
export function CodeForm({ pending, onDone, onBack }: { pending: string; onDone: (r: LoginResult) => void; onBack: () => void }) {
  const t = useT();
  const [code, setCode] = useState("");
  const { error, busy, submit } = useSubmit("code", () => loginTwoFactor(pending, code), onDone);
  return (
    <form onSubmit={submit} aria-labelledby="code-heading">
      <h2 id="code-heading">{t("auth.code.title")}</h2>
      <Field label={t("auth.code.label")} required>
        <Input
          value={code}
          onChange={(e) => setCode(e.target.value)}
          autoComplete="one-time-code"
          inputMode="text"
          autoFocus
        />
      </Field>
      <Hint>{t("auth.code.hint")}</Hint>
      {error && <Notice kind="error">{error}</Notice>}
      <Row actions as="p">
        <Button type="submit" disabled={busy}>
          {t("auth.code.verify")}
        </Button>
        <Button onClick={onBack}>
          {t("auth.code.back")}
        </Button>
      </Row>
    </form>
  );
}
