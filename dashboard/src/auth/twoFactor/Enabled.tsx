import { useState, type FormEvent } from "react";
import { disableTwoFactor, renewRecoveryCodes, type TwoFactorStatus } from "../../api";
import { Button, Field, Input, Notice, SecurityMeter, Switch, Text } from "../../components";
import { useT } from "../../i18n";
import { errorMessage } from "../../useApiList";

// A recovery code shows as five letters, a dash and five more.
const FEW_CODES_LEFT = 3;

export function Enabled({
  status,
  onCodes,
  onDisabled,
}: {
  status: TwoFactorStatus;
  onCodes: (codes: string[]) => void;
  onDisabled: () => void;
}) {
  const t = useT();
  const [action, setAction] = useState<"" | "renew" | "disable">("");
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const close = () => {
    setAction("");
    setPassword("");
    setCode("");
    setError("");
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      if (action === "renew") {
        onCodes(await renewRecoveryCodes(password, code));
      } else {
        await disableTwoFactor(password, code);
        onDisabled();
      }
      close();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <SecurityMeter
        tone="ok"
        title={t("account.twoFactor.meterOn")}
        text={t("account.twoFactor.isOn")}
        control={
          <Switch
            id="two-factor-switch"
            label={t("account.twoFactor.switch")}
            checked
            disabled={status.mandatory}
            title={status.mandatory ? t("account.twoFactor.mandatoryHover") : undefined}
            onChange={() => setAction("disable")}
          />
        }
      />
      <p>
        {t("account.twoFactor.codesLeft")} <strong>{status.recovery_codes_left}</strong>
      </p>
      {status.recovery_codes_left <= FEW_CODES_LEFT && (
        <Notice kind="warn" look="note" role="alert">
          {t("account.twoFactor.runningOut")}
        </Notice>
      )}
      {action === "" ? (
        <p className="row-actions">
          <Button onClick={() => setAction("renew")}>
            {t("account.twoFactor.makeNew")}
          </Button>
          {status.mandatory && <Text tone="muted">{t("account.twoFactor.cannotTurnOff")}</Text>}
        </p>
      ) : (
        <form onSubmit={(e) => void submit(e)}>
          <p>
            {action === "renew"
              ? t("account.twoFactor.renewWarning")
              : t("account.twoFactor.disableWarning")}{" "}
            {t("account.twoFactor.confirmHint")}
          </p>
          <Field label={t("account.twoFactor.yourPassword")} required>
            <Input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" />
          </Field>
          <Field label={t("account.twoFactor.codeOrRecovery")} required>
            <Input value={code} onChange={(e) => setCode(e.target.value)} autoComplete="one-time-code" />
          </Field>
          {error && <Notice kind="error">{error}</Notice>}
          <p className="row-actions">
            <Button type="submit" disabled={busy}>
              {action === "renew" ? t("account.twoFactor.makeNew") : t("account.twoFactor.turnOffShort")}
            </Button>
            <Button onClick={close}>
              {t("account.twoFactor.cancel")}
            </Button>
          </p>
        </form>
      )}
    </>
  );
}
