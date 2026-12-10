import { useEffect, useState } from "react";
import {
  fetchSecurity,
  saveSecurity,
  type PasskeyPolicy,
  type SecuritySettings,
  type TwoFactorPolicy,
} from "../api";
import { useT } from "../i18n";
import { Hint, Notice, Field, Select } from "../components";
import { errorMessage } from "../useApiList";

// Security is where admins choose who must use two-factor authentication and
// who must sign in with a passkey.
export function Security() {
  const t = useT();
  const [settings, setSettings] = useState<SecuritySettings | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    fetchSecurity(controller.signal).then(setSettings, (err: unknown) => {
      if (!controller.signal.aborted) setError(errorMessage(err));
    });
    return () => controller.abort();
  }, []);

  const change = async (change: { two_factor_policy?: TwoFactorPolicy; passkey_policy?: PasskeyPolicy }) => {
    setError("");
    try {
      setSettings(await saveSecurity(change));
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  return (
    <section aria-labelledby="security-heading" className="panel">
      <h3 id="security-heading">{t("users.security.title")}</h3>
      {error && <Notice kind="error">{error}</Notice>}
      {settings && (
        <>
          <Field label={t("users.security.who")}>
            <Select
              value={settings.two_factor_policy}
              disabled={!settings.two_factor_available}
              onChange={(e) => void change({ two_factor_policy: e.target.value as TwoFactorPolicy })}
              options={[
                { value: "off", label: t("users.security.nobody") },
                { value: "admins", label: t("users.security.admins") },
                { value: "all", label: t("users.security.all") },
              ]}
            />
          </Field>
          <Field label={t("users.security.passkeyWho")} hint={t("users.security.passkeyHint")}>
            <Select
              value={settings.passkey_policy ?? "off"}
              disabled={!settings.passkeys_available}
              onChange={(e) => void change({ passkey_policy: e.target.value as PasskeyPolicy })}
              options={[
                { value: "off", label: t("users.security.passkeyNobody") },
                { value: "admins", label: t("users.security.passkeyAdmins") },
              ]}
            />
          </Field>
        </>
      )}
      <Hint>{t("users.security.hint")}</Hint>
    </section>
  );
}
