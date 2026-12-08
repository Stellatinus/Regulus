import { useCallback, useState, type FormEvent } from "react";
import { can, createToken, fetchTokens, revokeToken, TOKEN_FORBIDDEN_PERMISSIONS, type ApiToken } from "./api";
import { formatAgo } from "./format";
import { permissionText } from "./hubTexts";
import { useT } from "./i18n";
import { useSession } from "./session";
import { ConfirmButton, CopyButton } from "./components";
import { errorMessage, useApiList } from "./useApiList";

// The state of a token, from its own fields: the hub keeps an ended token in
// the list for 30 days (TokenRetention), then deletes it (#417).
function stateOf(tk: ApiToken, now = Date.now()): "revoked" | "expired" | "active" {
  if (tk.revoked_at) return "revoked";
  if (tk.expires_at && Date.parse(tk.expires_at) <= now) return "expired";
  return "active";
}

// ApiTokens is Account → API tokens (#417): the own tokens (everybody's for
// whoever has tokens.manage), a form to make one and the secret, shown once.
// Making a token asks for the proof of the password through the usual dialog.
export function ApiTokens() {
  const t = useT();
  const session = useSession();
  const user = session?.user;
  const manage = can(user, "tokens.manage");
  const own = can(user, "tokens.create");
  const [all, setAll] = useState(!own && manage);
  const load = useCallback((signal: AbortSignal) => fetchTokens(all, signal), [all]);
  const [tokens, reload] = useApiList<ApiToken>(load);
  const [error, setError] = useState("");
  const [secret, setSecret] = useState<{ name: string; token: string } | null>(null);

  const revoke = async (tk: ApiToken) => {
    setError("");
    try {
      await revokeToken(tk.id);
    } catch (err) {
      setError(errorMessage(err));
    }
    reload();
  };

  return (
    <section aria-labelledby="tokens-heading" className="settings-card account-card">
      <div className="settings-card-head">
        <h3 id="tokens-heading" className="settings-card-title">
          {t("account.tokens.title")}
        </h3>
      </div>
      <p>{t("account.tokens.desc")}</p>
      {own && <NewToken onMade={(name, token) => { setSecret({ name, token }); reload(); }} />}
      {secret && (
        <div role="alert" className="callout">
          <strong>{t("account.tokens.secretTitle")}</strong>
          <p className="hint">{t("account.tokens.secretHint")}</p>
          <code className="mono wrap" data-testid="token-secret">{secret.token}</code>
          <p>
            <CopyButton text={secret.token} label={t("account.tokens.copy")} copiedLabel={t("account.tokens.copied")} />{" "}
            <button type="button" onClick={() => setSecret(null)}>
              {t("account.tokens.done")}
            </button>
          </p>
          <p className="hint">{t("account.tokens.usage")}</p>
        </div>
      )}
      {manage && own && (
        <label className="checkbox">
          <input type="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} /> {t("account.tokens.all")}
        </label>
      )}
      {tokens.kind === "loading" && <p>{t("account.loading")}</p>}
      {tokens.kind === "error" && <p role="alert">{t("account.tokens.loadError", { message: tokens.message })}</p>}
      {error && <p role="alert">{error}</p>}
      {tokens.kind === "ready" && tokens.items.length === 0 && <p>{t("account.tokens.empty")}</p>}
      {tokens.kind === "ready" && tokens.items.length > 0 && (
        <table className="cards">
          <thead>
            <tr>
              <th>{t("account.tokens.name")}</th>
              {all && <th>{t("account.tokens.owner")}</th>}
              <th>{t("account.tokens.permissions")}</th>
              <th>{t("account.tokens.expires")}</th>
              <th>{t("account.tokens.lastUsed")}</th>
              <th>{t("account.tokens.status")}</th>
              <th>
                <span className="visually-hidden">{t("account.sessions.actions")}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {tokens.items.map((tk) => {
              const state = stateOf(tk);
              return (
                <tr key={tk.id}>
                  <td data-label={t("account.tokens.name")} className="wrap">
                    {tk.name} <span className="mono hint">{tk.prefix}…</span>
                  </td>
                  {all && <td data-label={t("account.tokens.owner")}>{tk.owner}</td>}
                  <td data-label={t("account.tokens.permissions")} className="wrap">
                    {tk.permissions.map((p) => permissionText(t, p, p)).join(", ")}
                  </td>
                  <td data-label={t("account.tokens.expires")}>{tk.expires_at ? formatAgo(tk.expires_at, undefined, t) : t("account.tokens.noExpiry")}</td>
                  <td data-label={t("account.tokens.lastUsed")}>
                    {tk.last_used_at ? formatAgo(tk.last_used_at, undefined, t) : t("account.tokens.neverUsed")}
                    {tk.last_used_ip ? <span className="mono hint"> {tk.last_used_ip}</span> : null}
                  </td>
                  <td data-label={t("account.tokens.status")}>{t(`account.tokens.${state}`)}</td>
                  <td>
                    {state === "active" && (
                      <ConfirmButton
                        label={t("account.tokens.revokeNamed", { name: tk.name })}
                        message={t("account.tokens.revokeConfirm", { name: tk.name })}
                        confirmLabel={t("account.tokens.revokeYes")}
                        onConfirm={() => void revoke(tk)}
                      />
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
    </section>
  );
}

// The days a token may live, as the hub bounds them.
const MAX_DAYS = 3650;

function NewToken({ onMade }: { onMade: (name: string, token: string) => void }) {
  const t = useT();
  const session = useSession();
  const user = session?.user;
  // Only permissions the user holds, and none that no token can hold; the
  // read-only ones are ticked, which is what the hub gives by default.
  const offered = (user?.permissions ?? []).filter((p) => !TOKEN_FORBIDDEN_PERMISSIONS.includes(p));
  const [name, setName] = useState("");
  const [picked, setPicked] = useState<string[]>(() => offered.filter((p) => p.endsWith(".read")));
  const [days, setDays] = useState("90");
  const [never, setNever] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const n = Number(days);
    if (!name.trim()) return setError(t("account.tokens.newNoName"));
    if (picked.length === 0) return setError(t("account.tokens.newNoPermission"));
    if (!never && !(Number.isInteger(n) && n >= 1 && n <= MAX_DAYS)) return setError(t("account.tokens.newDays"));
    setError("");
    setBusy(true);
    try {
      const made = await createToken({ name: name.trim(), permissions: picked, expiresInDays: n, noExpiry: never });
      onMade(made.name, made.token);
      setName("");
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form onSubmit={submit} noValidate aria-label={t("account.tokens.new")}>
      <label className="popover-field">
        <span>{t("account.tokens.newName")}</span>
        <input value={name} maxLength={64} onChange={(e) => setName(e.target.value)} />
      </label>
      <fieldset>
        <legend>{t("account.tokens.newPermissions")}</legend>
        {offered.map((p) => (
          <label key={p} className="checkbox">
            <input
              type="checkbox"
              checked={picked.includes(p)}
              onChange={(e) => setPicked(e.target.checked ? [...picked, p] : picked.filter((x) => x !== p))}
            />{" "}
            <code>{p}</code> {permissionText(t, p, p)}
          </label>
        ))}
      </fieldset>
      <label className="popover-field">
        <span>{t("account.tokens.newExpiry")}</span>
        <input inputMode="numeric" value={days} disabled={never} onChange={(e) => setDays(e.target.value)} />
      </label>
      {can(user, "tokens.manage") && (
        <label className="checkbox">
          <input type="checkbox" checked={never} onChange={(e) => setNever(e.target.checked)} /> {t("account.tokens.newNoExpiry")}
        </label>
      )}
      <p>
        <button type="submit" className="btn primary" disabled={busy}>
          {t("account.tokens.make")}
        </button>
      </p>
      {error && <p role="alert">{error}</p>}
    </form>
  );
}
