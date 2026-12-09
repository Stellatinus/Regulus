import { useCallback, useState, type FormEvent } from "react";
import { can, changePassword, fetchSessions, revokeSession, type SessionInfo } from "./api";
import { ApiTokens } from "./ApiTokens";
import { useSession } from "./session";
import { formatAgo } from "./format";
import { TwoFactor } from "./TwoFactor";
import { useT } from "./i18n";
import { LanguageSelect, ThemeSwitch } from "./Appearance";
import { Button, Card, Field, Hint, Notice, PageHeader, StatusBadge, Input } from "./components";
import { describeUserAgent } from "./userAgent";
import { errorMessage, useApiList } from "./useApiList";

// deviceName says which browser on which system a session comes from
// ("Chrome 156 on Windows"), or the raw text when it is not recognised.
function deviceName(ua: string, t: ReturnType<typeof useT>): string {
  if (!ua) return t("account.sessions.unknown");
  const d = describeUserAgent(ua);
  if (!d.browser) return ua;
  const browser = d.version ? `${d.browser} ${d.version}` : d.browser;
  return d.os ? t("account.sessions.device", { browser, os: d.os }) : browser;
}

// AccountPage is where users change their password, set up two-factor
// authentication, end their sessions and choose the theme and the language.
export function AccountPage() {
  const t = useT();
  return (
    <section aria-labelledby="account-heading">
      <PageHeader id="account-heading" title={t("account.title")} />
      <AccountSecurity />
      <Appearance />
    </section>
  );
}

// AccountSecurity is the password, the second factor and the sessions: the
// "Account and security" tab of Settings.
export function AccountSecurity() {
  const user = useSession()?.user;
  return (
    <>
      <TwoFactor />
      <PasswordForm />
      <Sessions />
      {(can(user, "tokens.create") || can(user, "tokens.manage")) && <ApiTokens />}
    </>
  );
}

// Appearance holds the same theme and language switches as the top bar; both
// are saved in this browser.
function Appearance() {
  const t = useT();
  return (
    <Card as="section" variant="ruled" headingId="appearance-heading" title={t("account.appearance.title")}>
      <p className="label" id="theme-label">
        {t("app.theme")}
      </p>
      <ThemeSwitch />
      <label htmlFor="account-language" className="field-gap">
        {t("app.language")}
      </label>
      <div className="field-narrow">
        <LanguageSelect id="account-language" />
      </div>
      <Hint>{t("account.appearance.hint")}</Hint>
    </Card>
  );
}

function PasswordForm() {
  const t = useT();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [status, setStatus] = useState<{ kind: "idle" } | { kind: "done" } | { kind: "error"; message: string }>({ kind: "idle" });
  const [busy, setBusy] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setStatus({ kind: "idle" });
    setBusy(true);
    try {
      await changePassword(current, next);
      setCurrent("");
      setNext("");
      setStatus({ kind: "done" });
    } catch (err) {
      setStatus({ kind: "error", message: errorMessage(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card as="form" variant="ruled" title={t("account.password.title")} onSubmit={(e) => void submit(e)}>
      <Field label={t("account.password.current")}>
        <Input type="password" value={current} onChange={(e) => { setCurrent(e.target.value); setStatus({ kind: "idle" }); }} autoComplete="current-password" required />
      </Field>
      <Field label={t("account.password.new")}>
        <Input type="password" value={next} onChange={(e) => { setNext(e.target.value); setStatus({ kind: "idle" }); }} autoComplete="new-password" minLength={10} required />
      </Field>
      {status.kind === "error" && <Notice kind="error">{status.message}</Notice>}
      {status.kind === "done" && <Notice kind="success">{t("account.password.changed")}</Notice>}
      <Button type="submit" busy={busy}>
        {t("account.password.submit")}
      </Button>
    </Card>
  );
}

function Sessions() {
  const t = useT();
  const load = useCallback((signal: AbortSignal) => fetchSessions(signal), []);
  const [sessions, reload] = useApiList<SessionInfo>(load);
  const [error, setError] = useState("");

  const end = async (id: string) => {
    setError("");
    try {
      await revokeSession(id);
    } catch (err) {
      setError(errorMessage(err));
    }
    reload();
  };

  return (
    <Card
      as="section"
      variant="ruled"
      headingId="sessions-heading"
      title={t("settings.sessions.title")}
      description={t("settings.sessions.desc")}
      actions={sessions.kind === "ready" ? <StatusBadge state="ok">{t("settings.sessions.active", { n: sessions.items.length })}</StatusBadge> : undefined}
    >
      {sessions.kind === "loading" && <p>{t("account.loading")}</p>}
      {sessions.kind === "error" && <Notice kind="error">{t("account.sessions.loadError", { message: sessions.message })}</Notice>}
      {error && <Notice kind="error">{error}</Notice>}
      {sessions.kind === "ready" && (
        <table className="cards">
          <thead>
            <tr>
              <th>{t("account.sessions.browser")}</th>
              <th>{t("account.sessions.from")}</th>
              <th>{t("account.sessions.lastUsed")}</th>
              <th>
                <span className="visually-hidden">{t("account.sessions.actions")}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {sessions.items.map((s) => {
              const device = deviceName(s.user_agent, t);
              const from = s.remote_addr || t("account.sessions.unknown");
              const used = s.current ? t("account.sessions.thisOne") : formatAgo(s.last_used_at, undefined, t);
              return (
                <tr key={s.id}>
                  <td data-label={t("account.sessions.browser")} className="wrap" title={s.user_agent || undefined}>
                    {device}
                  </td>
                  <td data-label={t("account.sessions.from")} className="mono">
                    {from}
                  </td>
                  <td data-label={t("account.sessions.lastUsed")}>{used}</td>
                  <td>
                    {!s.current && (
                      <Button aria-label={t("account.sessions.signOutNamed", { device, from, used })} onClick={() => void end(s.id)}>
                        {t("account.sessions.signOut")}
                      </Button>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
    </Card>
  );
}
