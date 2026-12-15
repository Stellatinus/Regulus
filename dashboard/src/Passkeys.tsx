import { useCallback, useEffect, useState, type FormEvent } from "react";
import {
  ApiError,
  apiErrorText,
  beginPasskeyRegistration,
  fetchPasskeys,
  finishPasskeyRegistration,
  removePasskey,
  type Passkey,
  type PasskeyStatus,
} from "./api";
import { formatAgo } from "./format";
import { useT } from "./i18n";
import { Button, Card, Field, Input, Notice, Table } from "./components";
import { useSession } from "./session";
import { errorMessage } from "./useApiList";
import { createPasskey, PasskeyUnsupportedError } from "./passkeys";

type Load =
  | { kind: "loading" }
  | { kind: "error"; message: string }
  | { kind: "ready"; status: PasskeyStatus };

// Passkeys lets a user add, list and remove the passkeys of their account: a
// phone, a laptop or a security key (#50). A passkey signs in without a
// password and without the second factor.
export function Passkeys() {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const [load, setLoad] = useState<Load>({ kind: "loading" });
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<{ kind: "success" | "error"; text: string } | null>(null);
  const [removing, setRemoving] = useState("");

  const refresh = useCallback(() => {
    fetchPasskeys().then(
      (status) => setLoad({ kind: "ready", status }),
      (err: unknown) => {
        if (err instanceof ApiError && err.status === 401) return expired?.();
        setLoad({ kind: "error", message: errorMessage(err) });
      },
    );
  }, [expired]);

  useEffect(refresh, [refresh]);

  const add = async (e: FormEvent) => {
    e.preventDefault();
    setNotice(null);
    setBusy(true);
    try {
      const { ceremony, public_key } = await beginPasskeyRegistration();
      const credential = await createPasskey(public_key);
      await finishPasskeyRegistration(ceremony, name, credential);
      setName("");
      setNotice({ kind: "success", text: t("account.passkeys.added") });
      refresh();
    } catch (err) {
      setNotice({ kind: "error", text: addErrorText(t, err) });
    } finally {
      setBusy(false);
    }
  };

  const remove = async (p: Passkey) => {
    setNotice(null);
    setRemoving(p.id);
    try {
      await removePasskey(p.id);
      setNotice({ kind: "success", text: t("account.passkeys.removed") });
      refresh();
    } catch (err) {
      setNotice({ kind: "error", text: apiErrorText(t, err) });
    } finally {
      setRemoving("");
    }
  };

  return (
    <Card as="section" variant="ruled" headingId="passkeys-heading" title={t("account.passkeys.title")} description={t("account.passkeys.desc")}>
      {load.kind === "loading" && <p>{t("account.loading")}</p>}
      {load.kind === "error" && <Notice kind="error">{t("account.passkeys.loadError", { message: load.message })}</Notice>}
      {load.kind === "ready" && !load.status.available && (
        <Notice kind="warn" note role="none">
          {t("account.passkeys.unavailable")}
        </Notice>
      )}
      {load.kind === "ready" && load.status.available && (
        <>
          {load.status.requires_passkey && (
            <Notice kind="warn" note role="none">
              {load.status.passkeys.length === 0 ? t("account.passkeys.required") : t("account.passkeys.requiredKeep")}
            </Notice>
          )}
          {load.status.passkeys.length === 0 ? (
            <p>{t("account.passkeys.empty")}</p>
          ) : (
            <Table
              rows={load.status.passkeys}
              rowKey={(p) => p.id}
              columns={[
                { key: "name", header: t("account.passkeys.nameColumn"), render: (p) => p.name },
                { key: "created", header: t("account.passkeys.created"), render: (p) => formatAgo(p.created_at, undefined, t) },
                {
                  key: "used",
                  header: t("account.passkeys.lastUsed"),
                  render: (p) => (p.last_used_at ? formatAgo(p.last_used_at, undefined, t) : t("account.passkeys.never")),
                },
                {
                  key: "actions",
                  header: t("account.passkeys.actions"),
                  hideHeader: true,
                  render: (p) => (
                    <Button
                      busy={removing === p.id}
                      aria-label={t("account.passkeys.removeNamed", { name: p.name })}
                      onClick={() => void remove(p)}
                    >
                      {t("account.passkeys.remove")}
                    </Button>
                  ),
                },
              ]}
            />
          )}
          <form onSubmit={(e) => void add(e)}>
            <Field label={t("account.passkeys.name")} hint={t("account.passkeys.nameHint")}>
              <Input
                value={name}
                maxLength={64}
                placeholder={t("account.passkeys.namePlaceholder")}
                onChange={(e) => {
                  setName(e.target.value);
                  setNotice(null);
                }}
              />
            </Field>
            {notice && <Notice kind={notice.kind}>{notice.text}</Notice>}
            <Button type="submit" busy={busy}>
              {t("account.passkeys.add")}
            </Button>
          </form>
        </>
      )}
    </Card>
  );
}

// addErrorText says why a passkey was not added, in the page's language.
function addErrorText(t: ReturnType<typeof useT>, err: unknown): string {
  if (err instanceof PasskeyUnsupportedError) return t("account.passkeys.unsupported");
  if (err instanceof ApiError) return apiErrorText(t, err);
  return t("account.passkeys.failed", { message: errorMessage(err) });
}
