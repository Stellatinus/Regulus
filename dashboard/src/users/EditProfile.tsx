import { useCallback, useState, type FormEvent } from "react";
import { apiErrorText, fetchUserProfile, removeUserPicture, saveUserProfile, type Profile, type User } from "../api";
import { Avatar, Button, Dialog, Field, Input, Notice } from "../components";
import { useT } from "../i18n";
import { initialsOf, profileName, publishProfile, pictureOf } from "../profiles";
import { useApiList } from "../useApiList";

// EditProfileDialog changes the first name, last name and email of another
// account, and removes its picture (users.manage, #900). The username does not
// change. The hub asks for a recent proof of the password; the shared
// confirmation opens when it does, and the call is repeated. Only the fields
// that changed are sent, and the audit log names the fields, never the values
// (#864).
export function EditProfileDialog({ user, onClose, onSaved }: { user: User; onClose: () => void; onSaved: (text: string) => void }) {
  const t = useT();
  const load = useCallback(async (signal: AbortSignal) => [await fetchUserProfile(user.username, signal)], [user.username]);
  const [profile] = useApiList<Profile>(load);
  const title = t("users.profile.editTitle", { name: user.username });
  if (profile.kind !== "ready") {
    return (
      <Dialog title={title} onClose={onClose} onConfirm={onClose} cancelLabel={t("ui.cancel")} submitLabel={t("ui.close")} error={profile.kind === "error" ? profile.message : undefined}>
        {profile.kind === "loading" && <p>{t("users.loading")}</p>}
      </Dialog>
    );
  }
  return <EditForm user={user} first={profile.items[0]} onClose={onClose} onSaved={onSaved} />;
}

function EditForm({ user, first, onClose, onSaved }: { user: User; first: Profile; onClose: () => void; onSaved: (text: string) => void }) {
  const t = useT();
  const [saved, setSaved] = useState(first);
  const [form, setForm] = useState({ first_name: first.first_name, last_name: first.last_name, email: first.email });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [note, setNote] = useState("");

  const change: Partial<typeof form> = {};
  for (const k of ["first_name", "last_name", "email"] as const) {
    if (form[k].trim() !== saved[k]) change[k] = form[k].trim();
  }
  const changed = Object.keys(change).length > 0;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError("");
    setNote("");
    setBusy(true);
    try {
      const next = await saveUserProfile(user.username, change);
      publishProfile(user.username, next);
      onSaved(t("users.profile.saved", { name: user.username }));
    } catch (err) {
      setError(apiErrorText(t, err));
      setBusy(false);
    }
  };

  const dropPicture = async () => {
    setError("");
    setNote("");
    setBusy(true);
    try {
      await removeUserPicture(user.username);
      const next = { ...saved, has_picture: false };
      setSaved(next);
      publishProfile(user.username, next);
      setNote(t("users.profile.pictureRemoved"));
    } catch (err) {
      setError(apiErrorText(t, err));
    } finally {
      setBusy(false);
    }
  };

  const name = profileName(saved) || user.username;
  return (
    <Dialog
      title={t("users.profile.editTitle", { name: user.username })}
      description={t("users.profile.editDesc")}
      onClose={onClose}
      onSubmit={(e) => void submit(e)}
      busy={busy}
      error={error}
      cancelLabel={t("ui.cancel")}
      submitLabel={t("users.profile.save")}
      submitDisabled={!changed}
      noValidate
    >
      <div className="profile-edit-who">
        <Avatar size="sm" initials={initialsOf(name)} src={pictureOf(user.username, saved, false)} alt={t("users.profile.pictureOf", { name: user.username })} />
        {saved.has_picture && (
          <Button disabled={busy} onClick={() => void dropPicture()}>
            {t("users.profile.removePicture")}
          </Button>
        )}
      </div>
      {note && (
        <Notice kind="success" box>
          {note}
        </Notice>
      )}
      <Field label={t("settings.profile.first")}>
        <Input value={form.first_name} maxLength={80} autoComplete="off" onChange={(e) => setForm({ ...form, first_name: e.target.value })} />
      </Field>
      <Field label={t("settings.profile.last")}>
        <Input value={form.last_name} maxLength={80} autoComplete="off" onChange={(e) => setForm({ ...form, last_name: e.target.value })} />
      </Field>
      <Field label={t("settings.profile.email")}>
        <Input type="email" value={form.email} maxLength={254} autoComplete="off" onChange={(e) => setForm({ ...form, email: e.target.value })} />
      </Field>
    </Dialog>
  );
}
