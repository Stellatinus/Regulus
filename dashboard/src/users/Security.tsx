import { useEffect, useState } from "react";
import {
  fetchSecurity,
  saveSecurity,
  type PasskeyPolicy,
  type RoleInfo,
  type SecuritySettings,
  type TwoFactorPolicy,
} from "../api";
import { useT } from "../i18n";
import { Button, Checkbox, Field, Hint, Notice, Select } from "../components";
import { errorMessage } from "../useApiList";

const STEP_UP_OPTIONS = [300, 900, 1800, 3600, 14400, 28800, 43200, 0] as const;

function requiredRolesOf(settings: SecuritySettings, roles: RoleInfo[]): Set<string> {
  if (settings.two_factor_policy === "all") {
    return new Set(roles.map((r) => r.name));
  }
  if (settings.two_factor_policy === "admins") {
    return new Set(
      roles
        .filter((r) => r.permissions.includes("users.manage") || r.permissions.includes("roles.manage"))
        .map((r) => r.name),
    );
  }
  if (settings.two_factor_policy === "roles") {
    return new Set(settings.two_factor_roles ?? []);
  }
  return new Set();
}

// Security is where admins configure the step-up confirmation duration (#702),
// choose which roles must use two-factor authentication, and set the passkey
// policy.
export function Security({ roles = [] }: { roles?: RoleInfo[] }) {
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

  const change = async (patch: {
    two_factor_policy?: TwoFactorPolicy;
    two_factor_roles?: string[];
    passkey_policy?: PasskeyPolicy;
    step_up_max_seconds?: number;
  }) => {
    setError("");
    try {
      setSettings(await saveSecurity(patch));
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const stepUpLabel = (secs: number): string => {
    if (secs === 0) return t("users.security.stepUpUntilLogout");
    if (secs < 3600) return t("users.security.stepUpMinutes", { count: Math.round(secs / 60) });
    return t("users.security.stepUpHours", { count: Math.round(secs / 3600) });
  };

  const selectedRoles = settings ? requiredRolesOf(settings, roles) : new Set<string>();
  const toggleRole = (name: string) => {
    const next = new Set(selectedRoles);
    if (next.has(name)) next.delete(name);
    else next.add(name);
    const list = Array.from(next);
    void change({
      two_factor_policy: list.length > 0 ? "roles" : "off",
      two_factor_roles: list,
    });
  };

  const currentStepUp = settings?.step_up_max_seconds ?? 300;
  const stepUpValues: number[] = [...STEP_UP_OPTIONS];
  if (!stepUpValues.includes(currentStepUp)) stepUpValues.unshift(currentStepUp);

  return (
    <section aria-labelledby="security-heading" className="panel">
      <h3 id="security-heading">{t("users.security.title")}</h3>
      {error && <Notice kind="error">{error}</Notice>}
      {settings && (
        <>
          <Field
            label={t("users.security.stepUpLabel")}
            hint={t("users.security.stepUpHint")}
          >
            <Select
              value={String(currentStepUp)}
              onChange={(e) => void change({ step_up_max_seconds: Number(e.target.value) })}
              options={stepUpValues.map((v) => ({
                value: String(v),
                label: stepUpLabel(v),
              }))}
            />
          </Field>

          <fieldset className="security-roles" disabled={!settings.two_factor_available}>
            <legend>{t("users.security.who")}</legend>
            {roles.length > 0 ? (
              <>
                <div className="security-roles-list">
                  {roles.map((r) => (
                    <Checkbox
                      key={r.name}
                      variant="check"
                      checked={selectedRoles.has(r.name)}
                      disabled={!settings.two_factor_available}
                      label={r.name}
                      onChange={() => toggleRole(r.name)}
                    />
                  ))}
                </div>
                <div className="row-actions">
                  <Button
                    disabled={!settings.two_factor_available || settings.two_factor_policy === "all"}
                    onClick={() => void change({ two_factor_policy: "all" })}
                  >
                    {t("users.security.selectAll")}
                  </Button>
                  <Button
                    disabled={!settings.two_factor_available || settings.two_factor_policy === "off"}
                    onClick={() => void change({ two_factor_policy: "off" })}
                  >
                    {t("users.security.selectNone")}
                  </Button>
                </div>
              </>
            ) : (
              <Select
                aria-label={t("users.security.who")}
                value={settings.two_factor_policy === "roles" ? "off" : settings.two_factor_policy}
                disabled={!settings.two_factor_available}
                onChange={(e) => void change({ two_factor_policy: e.target.value as TwoFactorPolicy })}
                options={[
                  { value: "off", label: t("users.security.nobody") },
                  { value: "admins", label: t("users.security.admins") },
                  { value: "all", label: t("users.security.all") },
                ]}
              />
            )}
            <Hint>{t("users.security.hint")}</Hint>
          </fieldset>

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
    </section>
  );
}
