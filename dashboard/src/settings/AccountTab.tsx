import { useEffect, useRef, useState, type FormEvent } from "react";
import { AccountSecurity } from "../AccountPage";
import {
  ApiError,
  apiErrorText,
  CODE_REQUIRED,
  fetchProfile,
  MAX_PICTURE_BYTES,
  pictureUrl,
  reauthenticate,
  REAUTH_REQUIRED,
  removePicture,
  saveProfile,
  notifyProfileChanged,
  uploadPicture,
  type Profile,
} from "../api";
import { Avatar, Button, Card, Field, Hint, Input, Modal, Notice, ProfileHero, Tag, Row } from "../components";
import { useT } from "../i18n";
import { useSession } from "../session";

// bytesToBase64 turns the file into the text the hub takes, in pieces so a
// large file does not overflow the call stack.
function bytesToBase64(bytes: Uint8Array): string {
  let out = "";
  for (let i = 0; i < bytes.length; i += 0x8000) out += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(out);
}

// The browser's own time zone: what the dashboard uses while the account has
// none (#865).
export const browserZone = (): string => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

// AccountTab is "Account and security" of Settings, in the order of design V4:
// the profile head, the personal information, security and two-factor, the
// sessions, then what V4 does not have (API tokens).
export function AccountTab() {
  const t = useT();
  const user = useSession()?.user;
  const username = user?.username ?? "";
  const [profile, setProfile] = useState<Profile | null>(null);
  const [form, setForm] = useState({ first_name: "", last_name: "", email: "" });
  const [notice, setNotice] = useState<{ kind: "success" | "error"; text: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const file = useRef<HTMLInputElement>(null);
  // The confirmation of a new email address (#864) is a window of this card,
  // like every other confirmation of the dashboard: it stays open until the
  // person confirms the password or cancels.
  const [confirming, setConfirming] = useState(false);
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  // The code field shows when the account has two-factor on, or once the hub
  // asked for one (two-factor turned on since the page loaded).
  const [needCode, setNeedCode] = useState(false);
  const [confirmError, setConfirmError] = useState<string | null>(null);
  const askCode = (user?.two_factor ?? false) || needCode;

  useEffect(() => {
    const c = new AbortController();
    fetchProfile(c.signal).then(
      (p) => {
        setProfile(p);
        setForm({ first_name: p.first_name, last_name: p.last_name, email: p.email });
      },
      () => undefined, // the fields stay empty and the page works as before
    );
    return () => c.abort();
  }, []);

  const fullName = [profile?.first_name, profile?.last_name].filter(Boolean).join(" ");
  // The hub asks for the password only when the address really changes, so the
  // field says so before the window appears.
  const emailChanged = profile !== null && form.email.trim() !== profile.email;

  const saved = (p: Profile) => {
    setProfile(p);
    notifyProfileChanged();
    setForm({ first_name: p.first_name, last_name: p.last_name, email: p.email });
    setNotice({ kind: "success", text: t("settings.profile.saved") });
    setPassword("");
    setCode("");
    setConfirmError(null);
    setNeedCode(false);
    setConfirming(false);
  };

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setNotice(null);
    try {
      saved(await saveProfile(form));
    } catch (err) {
      if (err instanceof ApiError && err.code === REAUTH_REQUIRED) {
        // A new address needs a recent proof of the password: ask for it in
        // the window, which waits for the person.
        setPassword("");
        setCode("");
        setConfirmError(null);
        setConfirming(true);
      } else {
        setNotice({ kind: "error", text: apiErrorText(t, err) });
      }
    } finally {
      setBusy(false);
    }
  };

  const confirmPassword = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setConfirmError(null);
    try {
      await reauthenticate(password, askCode ? code.trim() : undefined);
      saved(await saveProfile(form));
    } catch (err) {
      if (err instanceof ApiError && err.code === CODE_REQUIRED) {
        setNeedCode(true);
        setConfirmError(t("auth.stepUp.codeHint"));
      } else {
        setConfirmError(apiErrorText(t, err));
      }
    } finally {
      setBusy(false);
    }
  };

  const cancelConfirm = () => {
    setConfirming(false);
    setPassword("");
    setCode("");
    setNeedCode(false);
    setConfirmError(null);
    setNotice({ kind: "error", text: t("settings.profile.emailNotSaved") });
  };

  const choose = async (f: File | undefined) => {
    if (!f) return;
    setNotice(null);
    if (f.size > MAX_PICTURE_BYTES) {
      setNotice({ kind: "error", text: t("hub.error.picture_too_large", { max_kb: MAX_PICTURE_BYTES >> 10 }) });
      return;
    }
    setBusy(true);
    try {
      setProfile(await uploadPicture(bytesToBase64(new Uint8Array(await f.arrayBuffer()))));
      notifyProfileChanged();
      setNotice({ kind: "success", text: t("settings.profile.photoSaved") });
    } catch (err) {
      setNotice({ kind: "error", text: apiErrorText(t, err) });
    } finally {
      setBusy(false);
      if (file.current) file.current.value = "";
    }
  };

  const dropPicture = async () => {
    setBusy(true);
    setNotice(null);
    try {
      await removePicture();
      notifyProfileChanged();
      setProfile((p) => (p ? { ...p, has_picture: false } : p));
      setNotice({ kind: "success", text: t("settings.profile.photoRemoved") });
    } catch (err) {
      setNotice({ kind: "error", text: apiErrorText(t, err) });
    } finally {
      setBusy(false);
    }
  };

  const initials = (fullName || username).split(/\s+/).map((w) => w[0]).join("").slice(0, 2).toUpperCase();
  return (
    <>
      <ProfileHero
        avatar={<Avatar initials={initials} src={profile?.has_picture ? pictureUrl(profile.picture_version) : undefined} alt={t("settings.profile.photoAlt")} />}
        name={fullName || username}
        badge={<Tag variant="role">{user?.role}</Tag>}
        line={`@${username}`}
        note={profile?.timezone ? t("settings.profile.timezoneSaved", { zone: profile.timezone }) : t("settings.profile.timezone", { zone: profile?.browser_timezone || browserZone() })}
        actions={
          <>
            <Input ref={file} type="file" accept="image/png,image/jpeg" hidden aria-label={t("settings.profile.choosePhoto")} onChange={(e) => void choose(e.target.files?.[0])} />
            <Button variant="cta" disabled={busy} onClick={() => file.current?.click()}>
              {t("settings.profile.changePhoto")}
            </Button>
            {profile?.has_picture && (
              <Button disabled={busy} onClick={() => void dropPicture()}>
                {t("settings.profile.removePhoto")}
              </Button>
            )}
          </>
        }
      />
      <Card
        variant="ruled"
        headingId="profile-heading"
        title={t("settings.profile.title")}
        description={t("settings.profile.desc")}
        as="form"
        onSubmit={(e) => void save(e)}
      >
        <div className="field-grid">
          <Field label={t("settings.profile.first")}>
            <Input value={form.first_name} maxLength={80} autoComplete="given-name" onChange={(e) => setForm({ ...form, first_name: e.target.value })} />
          </Field>
          <Field label={t("settings.profile.last")}>
            <Input value={form.last_name} maxLength={80} autoComplete="family-name" onChange={(e) => setForm({ ...form, last_name: e.target.value })} />
          </Field>
          <Field label={t("settings.profile.email")} hint={t(emailChanged ? "settings.profile.emailNeedsPassword" : "settings.profile.emailHint")}>
            <Input type="email" value={form.email} maxLength={254} autoComplete="email" onChange={(e) => setForm({ ...form, email: e.target.value })} />
          </Field>
          <Field label={t("settings.profile.username")}>
            <Input mono value={username} readOnly />
          </Field>
        </div>
        {notice && (
          <Notice kind={notice.kind} box>
            {notice.text}
          </Notice>
        )}
        <div className="card-actions">
          <Button variant="cta" type="submit" busy={busy}>
            {t("settings.profile.save")}
          </Button>
        </div>
      </Card>
      {confirming && (
        <Modal labelId="profile-confirm-heading" onClose={cancelConfirm}>
          <form onSubmit={(e) => void confirmPassword(e)}>
            <h3 id="profile-confirm-heading">{t("auth.stepUp.title")}</h3>
            <p>{t("settings.profile.emailNeedsPassword")}</p>
            <Field label={t("auth.stepUp.password")} required>
              <Input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" autoFocus />
            </Field>
            {askCode && (
              <>
                <Field label={t("auth.stepUp.code")} required>
                  <Input value={code} onChange={(e) => setCode(e.target.value)} autoComplete="one-time-code" />
                </Field>
                <Hint>{t("auth.stepUp.codeHint")}</Hint>
              </>
            )}
            {confirmError && (
              <Notice kind="error" box>
                {confirmError}
              </Notice>
            )}
            <Row actions as="p">
              <Button type="submit" busy={busy}>
                {t("auth.stepUp.confirm")}
              </Button>
              <Button onClick={cancelConfirm}>{t("auth.stepUp.cancel")}</Button>
            </Row>
          </form>
        </Modal>
      )}
      <AccountSecurity />
    </>
  );
}
