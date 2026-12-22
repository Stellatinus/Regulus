import { useState, type FormEvent } from "react";
import { enableTwoFactor, startTwoFactor, type TwoFactorSetup } from "../../api";
import { Button, Field, Input, Notice, SecurityMeter, Switch } from "../../components";
import { useT } from "../../i18n";
import { errorMessage } from "../../useApiList";

export function Disabled({ mandatory, onEnabled }: { mandatory: boolean; onEnabled: (codes: string[]) => void }) {
  const t = useT();
  const [password, setPassword] = useState("");
  const [setup, setSetup] = useState<TwoFactorSetup | null>(null);
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  // The switch asks to turn it on; when the hub requires it the form is always open.
  const [asked, setAsked] = useState(false);

  const start = async (e: FormEvent) => {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      setSetup(await startTwoFactor(password));
      setPassword("");
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const confirm = async (e: FormEvent) => {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      onEnabled(await enableTwoFactor(code));
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  if (!setup) {
    return (
      <>
        <SecurityMeter
          tone="warn"
          title={t("account.twoFactor.meterOff")}
          text={t("account.twoFactor.meterOffText")}
          control={<Switch id="two-factor-switch" label={t("account.twoFactor.switch")} checked={asked || mandatory} onChange={(on) => setAsked(on)} />}
        />
        {mandatory ? (
          <p role="status" className="note warn">
            {t("account.twoFactor.mandatoryNotice")}
          </p>
        ) : (
          <p>{t("account.twoFactor.intro")}</p>
        )}
        {(asked || mandatory) && (
      <form onSubmit={(e) => void start(e)}>
        <Field label={t("account.twoFactor.yourPassword")} required>
          <Input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" />
        </Field>
        {error && <Notice kind="error">{error}</Notice>}
        <Button type="submit" disabled={busy}>
          {t("account.twoFactor.setUp")}
        </Button>
      </form>
        )}
      </>
    );
  }

  return (
    <form onSubmit={(e) => void confirm(e)}>
      <p>{t("account.twoFactor.scan")}</p>
      <img className="qr" src={setup.qr} alt={t("account.twoFactor.qrAlt")} width={180} height={180} />
      <p>
        {t("account.twoFactor.key")} <code aria-label={t("account.twoFactor.secretKey")}>{setup.secret}</code>
      </p>
      <Field label={t("account.twoFactor.enterCode")} required>
        <Input
          value={code}
          onChange={(e) => setCode(e.target.value)}
          inputMode="numeric"
          autoComplete="one-time-code"
          pattern="[0-9 ]*"
        />
      </Field>
      {error && <Notice kind="error">{error}</Notice>}
      <Button type="submit" disabled={busy}>
        {t("account.twoFactor.turnOn")}
      </Button>
    </form>
  );
}
