import { useCallback, useState, type FormEvent } from "react";
import { can, createToken, fetchTokens, revokeToken, updateToken, rotateToken, TOKEN_FORBIDDEN_PERMISSIONS, type ApiToken } from "./api";
import { formatAgo } from "./format";
import { permissionText } from "./hubTexts";
import { useT } from "./i18n";
import { useSession } from "./session";
import { Button, Card, ConfirmButton, CopyButton, Hint, Notice, Table, Checkbox, Input, Field, Dialog, StatusBadge, Text } from "./components";
import { errorMessage, useApiList } from "./useApiList";

// Over 300 lines on purpose: the token list and the two dialogs that make and edit a token
// share the permissions and the states of a token.

// The state of a token, from its own fields: the hub keeps an ended token in
// the list for 30 days (TokenRetention), then deletes it (#417).
function stateOf(tk: ApiToken, now = Date.now()): "revoked" | "expired" | "active" {
  if (tk.revoked_at) return "revoked";
  if (tk.expires_at && Date.parse(tk.expires_at) <= now) return "expired";
  return "active";
}

const stateTone = { active: "ok", revoked: "crit", expired: "neutral" } as const;

// ApiTokens is Account → API tokens (#417, #776): what a token is for, the
// list of the own tokens (everybody's for whoever has tokens.manage), a dialog
// to make one, and the secret, shown once with a curl line against this hub.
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
  const [making, setMaking] = useState(false);
  const [editing, setEditing] = useState<ApiToken | null>(null);
  const [rotating, setRotating] = useState(false);
  const origin = typeof window === "undefined" ? "" : window.location.origin;
  const curlLine = secret ? `curl -H "Authorization: Bearer ${secret.token}" ${origin}/api/agents` : "";

  const revoke = async (tk: ApiToken) => {
    setError("");
    try {
      await revokeToken(tk.id);
    } catch (err) {
      setError(errorMessage(err));
    }
    reload();
  };

  const saveEdit = async (tk: ApiToken, name: string, note: string) => {
    setError("");
    try {
      await updateToken(tk.id, name, note);
      setEditing(null);
      reload();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const doRotate = async (tk: ApiToken) => {
    setError("");
    setRotating(true);
    try {
      const made = await rotateToken(tk.id, 24);
      setSecret({ name: made.name, token: made.token });
      reload();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setRotating(false);
    }
  };

  return (
    <Card
      as="section"
      variant="ruled"
      headingId="tokens-heading"
      title={t("account.tokens.title")}
      actions={
        own ? (
          <Button variant="primary" onClick={() => setMaking(true)}>
            {t("account.tokens.add")}
          </Button>
        ) : undefined
      }
    >
      <p>{t("account.tokens.desc")}</p>
      <p>{t("account.tokens.introUse")}</p>
      <Hint>
        {t("account.tokens.introDocs")}{" "}
        <a href="/api/openapi.yaml" target="_blank" rel="noreferrer">
          {t("account.tokens.reference")}
        </a>
      </Hint>
      <p>
        <a href="#/settings/api">
          {t("account.tokens.reference")}
        </a>{" "}
        <Hint as="span">{t("account.tokens.referenceHint")}</Hint>
      </p>
      {secret && (
        <Notice kind="warn" look="callout" role="alert" as="div">
          <strong>{t("account.tokens.secretTitle")}</strong>
          <Hint>{t("account.tokens.secretHint")}</Hint>
          <Text as="code" mono className="wrap" data-testid="token-secret">
            {secret.token}
          </Text>
          <p>
            <CopyButton text={secret.token} label={t("account.tokens.copy")} copiedLabel={t("account.tokens.copied")} />{" "}
            <Button onClick={() => setSecret(null)}>{t("account.tokens.done")}</Button>
          </p>
          <Hint>{t("account.tokens.usage")}</Hint>
          <Text as="code" mono className="wrap" data-testid="token-curl">
            {curlLine}
          </Text>
          <p>
            <CopyButton text={curlLine} label={t("account.tokens.copyCurl")} copiedLabel={t("account.tokens.copied")} />
          </p>
        </Notice>
      )}
      {manage && own && (
        <Checkbox labelClassName="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} label={t("account.tokens.all")} />
      )}
      {tokens.kind === "loading" && <p>{t("account.loading")}</p>}
      {tokens.kind === "error" && <Notice kind="error">{t("account.tokens.loadError", { message: tokens.message })}</Notice>}
      {error && <Notice kind="error">{error}</Notice>}
      {tokens.kind === "ready" && (
        <Table
          rows={tokens.items}
          rowKey={(tk) => String(tk.id)}
          empty={
            <div className="empty">
              <strong>{t("account.tokens.emptyTitle")}</strong>
              <p>{t("account.tokens.emptyText")}</p>
              {own && (
                <Button variant="primary" onClick={() => setMaking(true)}>
                  {t("account.tokens.new")}
                </Button>
              )}
            </div>
          }
          columns={[
            {
              key: "name",
              header: t("account.tokens.name"),
              className: "wrap",
              render: (tk) => (
                <>
                  {tk.name} <span className="mono hint">{tk.prefix}…</span>
                </>
              ),
            },
            ...(all ? [{ key: "owner", header: t("account.tokens.owner"), render: (tk: (typeof tokens.items)[number]) => tk.owner }] : []),
            {
              key: "permissions",
              header: t("account.tokens.permissions"),
              className: "wrap",
              render: (tk) => tk.permissions.map((p) => permissionText(t, p, p)).join(", "),
            },
            { key: "created", header: t("account.tokens.created"), render: (tk) => formatAgo(tk.created_at, undefined, t) },
            {
              key: "expires",
              header: t("account.tokens.expires"),
              render: (tk) => {
                const base = tk.expires_at ? formatAgo(tk.expires_at, undefined, t) : t("account.tokens.noExpiry");
                if (tk.expires_at && stateOf(tk) === "active") {
                  const days = Math.ceil((Date.parse(tk.expires_at) - Date.now()) / 86400_000);
                  if (days <= 14) return <>{base} <StatusBadge variant="pill" tone="warn">{t("account.tokens.expiresIn", { days })}</StatusBadge></>;
                }
                return base;
              },
            },
            {
              key: "lastUsed",
              header: t("account.tokens.lastUsed"),
              render: (tk) => (
                <>
                  {tk.last_used_at ? formatAgo(tk.last_used_at, undefined, t) : t("account.tokens.neverUsed")}
                  {tk.last_used_ip ? <span className="mono hint"> {tk.last_used_ip}</span> : null}
                </>
              ),
            },
            {
              key: "status",
              header: t("account.tokens.status"),
              render: (tk) => (
                <StatusBadge variant="pill" tone={stateTone[stateOf(tk)]}>
                  {t(`account.tokens.${stateOf(tk)}`)}
                </StatusBadge>
              ),
            },
          ]}
          actions={{
            header: t("account.sessions.actions"),
            name: (tk) => tk.name,
            render: (tk) => (
              <>
                <Button variant="action" onClick={() => setEditing(tk)}>
                  {t("account.tokens.edit")}
                </Button>
                {stateOf(tk) === "active" && (
                  <Button variant="action" disabled={rotating} onClick={() => void doRotate(tk)}>
                    {t("account.tokens.rotate")}
                  </Button>
                )}
                {stateOf(tk) === "active" && (
                  <ConfirmButton
                    label={t("account.tokens.revokeNamed", { name: tk.name })}
                    message={t("account.tokens.revokeConfirm", { name: tk.name })}
                    confirmLabel={t("account.tokens.revokeYes")}
                    onConfirm={() => void revoke(tk)}
                  />
                )}
                <a href={`#/users/activity?q=${encodeURIComponent(tk.prefix)}`}>{t("account.tokens.activity")}</a>
              </>
            ),
          }}
        />
      )}
      {making && (
        <NewToken
          onClose={() => setMaking(false)}
          onMade={(name, token) => {
            setMaking(false);
            setSecret({ name, token });
            reload();
          }}
        />
      )}
      {editing && (
        <EditToken token={editing} onClose={() => setEditing(null)} onSave={(name, note) => void saveEdit(editing, name, note)} />
      )}
    </Card>
  );
}

function EditToken({ token, onClose, onSave }: { token: ApiToken; onClose: () => void; onSave: (name: string, note: string) => void }) {
  const t = useT();
  const [name, setName] = useState(token.name);
  const [note, setNote] = useState(token.note);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return setError(t("account.tokens.newNoName"));
    if (note.trim().length > 200) return setError(t("account.tokens.noteHint"));
    setError("");
    setBusy(true);
    onSave(name.trim(), note.trim());
    setBusy(false);
  };
  return (
    <Dialog title={t("account.tokens.editTitle")} onClose={onClose} onSubmit={submit} busy={busy} error={error || undefined} submitLabel={t("account.tokens.save")} cancelLabel={t("account.tokens.cancel")} submitVariant="primary">
      <Field label={t("account.tokens.newName")}>
        <Input value={name} maxLength={64} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label={t("account.tokens.note")} hint={t("account.tokens.noteHint")}>
        <Input value={note} maxLength={200} onChange={(e) => setNote(e.target.value)} />
      </Field>
    </Dialog>
  );
}

// The days a token may live, as the hub bounds them.
const MAX_DAYS = 3650;

// NewToken is the dialog that makes a token: a name, the permissions, the
// lifetime (and, for a token manager, a token that never expires).
function NewToken({ onMade, onClose }: { onMade: (name: string, token: string) => void; onClose: () => void }) {
  const t = useT();
  const session = useSession();
  const user = session?.user;
  // Only permissions the user holds, and none that no token can hold; the
  // read-only ones are ticked, which is what the hub gives by default.
  const offered = (user?.permissions ?? []).filter((p) => !TOKEN_FORBIDDEN_PERMISSIONS.includes(p));
  const [name, setName] = useState("");
  const [note, setNote] = useState("");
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
      const made = await createToken({ name: name.trim(), note: note.trim(), permissions: picked, expiresInDays: n, noExpiry: never });
      onMade(made.name, made.token);
    } catch (err) {
      setError(errorMessage(err));
      setBusy(false);
    }
  };

  return (
    <Dialog
      title={t("account.tokens.new")}
      description={t("account.tokens.newIntro")}
      onClose={onClose}
      onSubmit={submit}
      noValidate
      busy={busy}
      error={error || undefined}
      submitLabel={t("account.tokens.make")}
      cancelLabel={t("account.tokens.cancel")}
      submitVariant="primary"
    >
      <Field label={t("account.tokens.newName")}>
        <Input value={name} maxLength={64} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label={t("account.tokens.note")} hint={t("account.tokens.noteHint")}>
        <Input value={note} maxLength={200} onChange={(e) => setNote(e.target.value)} />
      </Field>
      <fieldset>
        <legend>{t("account.tokens.newPermissions")}</legend>
        {offered.map((p) => (
          <Checkbox key={p} labelClassName="checkbox" checked={picked.includes(p)} onChange={(e) => setPicked(e.target.checked ? [...picked, p] : picked.filter((x) => x !== p))} label={<><code>{p}</code> {permissionText(t, p, p)}</>} />
        ))}
      </fieldset>
      <Field label={t("account.tokens.newExpiry")}>
        <Input inputMode="numeric" value={days} disabled={never} onChange={(e) => setDays(e.target.value)} />
      </Field>
      {can(user, "tokens.manage") && (
        <Checkbox labelClassName="checkbox" checked={never} onChange={(e) => setNever(e.target.checked)} label={t("account.tokens.newNoExpiry")} />
      )}
    </Dialog>
  );
}
