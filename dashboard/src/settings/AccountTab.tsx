import { useEffect, useRef, useState, type FormEvent } from "react";
import { AccountSecurity } from "../AccountPage";
import { apiErrorText, fetchProfile, MAX_PICTURE_BYTES, pictureUrl, removePicture, saveProfile, uploadPicture, type Profile } from "../api";
import { Avatar, Button, Card, Field, Notice, ProfileHero, Tag, Input } from "../components";
import { useT } from "../i18n";
import { useSession } from "../session";

// bytesToBase64 turns the file into the text the hub takes, in pieces so a
// large file does not overflow the call stack.
function bytesToBase64(bytes: Uint8Array): string {
  let out = "";
  for (let i = 0; i < bytes.length; i += 0x8000) out += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(out);
}

// The browser's own time zone: the only one the dashboard can name until a
// user can keep one (#865).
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

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setNotice(null);
    try {
      const p = await saveProfile(form);
      setProfile(p);
      setForm({ first_name: p.first_name, last_name: p.last_name, email: p.email });
      setNotice({ kind: "success", text: t("settings.profile.saved") });
    } catch (err) {
      setNotice({ kind: "error", text: apiErrorText(t, err) });
    } finally {
      setBusy(false);
    }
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
        note={t("settings.profile.timezone", { zone: browserZone() })}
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
          <Field label={t("settings.profile.email")} hint={t("settings.profile.emailHint")}>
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
      <AccountSecurity />
    </>
  );
}
