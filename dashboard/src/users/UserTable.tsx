import { useCallback, useState, type FormEvent } from "react";
import { createReset, deleteUser, displayName, fetchUserProfile, removeUserPicture, saveUserProfile, userPictureUrl, fetchUsers, resetUserTwoFactor, updateUser, type PasswordReset, type Profile, type Role, type RoleInfo, type User } from "../api";
import { formatAgo } from "../format";
import { useT } from "../i18n";
import { Avatar, Button, ConfirmButton, DetailsDialog, Dialog, Field, FormGrid, FactList, Input, Notice, RowMenu, StatusBadge, Table, useModal, Select, icons } from "../components";
import { errorMessage, useApiList } from "../useApiList";
import { NewUserForm, ResetLink } from "./NewUserForm";
import { PlusButton } from "./PlusButton";

// RoleOptions lists the roles of an account's select, keeping a role that has
// since been removed from the list so it still shows.
export function RoleOptions({ roles, current }: { roles: RoleInfo[]; current?: Role }) {
  const names = roles.map((r) => r.name);
  if (current && !names.includes(current)) names.push(current);
  return (
    <>
      {names.map((n) => (
        <option key={n} value={n}>
          {n}
        </option>
      ))}
    </>
  );
}

// ProfileDialog shows what the hub knows about another account: its role and
// state, and the profile of #864 (the names, the email and the picture).
function ProfileDialog({ user, onClose }: { user: User; onClose: () => void }) {
  const t = useT();
  const load = useCallback(async (signal: AbortSignal) => [await fetchUserProfile(user.username, signal)], [user.username]);
  const [profile] = useApiList<Profile>(load);
  const none = t("users.profile.none");
  return (
    <DetailsDialog title={t("users.profile.title", { name: user.username })} onClose={onClose}>
      {profile.kind === "loading" && <p>{t("users.loading")}</p>}
      {profile.kind === "error" && <Notice kind="error">{profile.message}</Notice>}
      {profile.kind === "ready" && (
        <>
          <FactList
            items={[
              { name: t("users.profile.account"), value: user.username },
              { name: t("users.profile.name"), value: [profile.items[0].first_name, profile.items[0].last_name].filter(Boolean).join(" ") || none },
              { name: t("users.profile.email"), value: profile.items[0].email || none },
              { name: t("users.col.role"), value: user.role },
              { name: t("users.col.status"), value: user.disabled ? t("users.status.disabled") : t("users.status.active") },
              { name: t("users.col.twoFactor"), value: user.two_factor ? t("users.twoFactor.on") : t("users.twoFactor.off") },
              { name: t("users.col.created"), value: formatAgo(user.created_at, undefined, t) },
            ]}
          />
          {profile.items[0].has_picture && (
            <img
              className="profile-picture"
              src={userPictureUrl(user.username, profile.items[0].picture_version)}
              alt={t("users.profile.pictureOf", { name: user.username })}
            />
          )}
        </>
      )}
    </DetailsDialog>
  );
}

// EditProfileDialog changes another account's names and email and can remove
// its picture (#900). The hub asks for the step-up (the shared confirmation
// opens by itself) and writes the names of the fields to the audit log, never
// the values; the audit log keeps showing the username.
function EditProfileDialog({ user, onClose, onSaved }: { user: User; onClose: () => void; onSaved: () => void }) {
  const t = useT();
  const [form, setForm] = useState({ first_name: user.first_name ?? "", last_name: user.last_name ?? "", email: user.email ?? "" });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await saveUserProfile(user.username, form);
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };
  const dropPicture = async () => {
    setBusy(true);
    setError("");
    try {
      await removeUserPicture(user.username);
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      title={t("users.profile.edit.title", { name: user.username })}
      onClose={onClose}
      onSubmit={(e) => void submit(e)}
      busy={busy}
      error={error || undefined}
      submitLabel={t("users.profile.edit.save")}
      cancelLabel={t("users.profile.edit.cancel")}
    >
      <FormGrid>
        <Field label={t("users.profile.firstName")}>
          <Input value={form.first_name} maxLength={80} autoComplete="off" onChange={(e) => setForm({ ...form, first_name: e.target.value })} />
        </Field>
        <Field label={t("users.profile.lastName")}>
          <Input value={form.last_name} maxLength={80} autoComplete="off" onChange={(e) => setForm({ ...form, last_name: e.target.value })} />
        </Field>
      </FormGrid>
      <Field label={t("users.profile.email")}>
        <Input type="email" value={form.email} maxLength={254} autoComplete="off" onChange={(e) => setForm({ ...form, email: e.target.value })} />
      </Field>
      {user.has_picture && (
        <Button variant="danger" disabled={busy} onClick={() => void dropPicture()}>
          {t("users.profile.removePicture", { name: user.username })}
        </Button>
      )}
    </Dialog>
  );
}

export function UserTable({ self, roles }: { self: string; roles: RoleInfo[] }) {
  const t = useT();
  const load = useCallback((signal: AbortSignal) => fetchUsers(signal), []);
  const [users, reload] = useApiList<User>(load);
  const [error, setError] = useState("");
  const [reset, setReset] = useState<PasswordReset | null>(null);
  const [profile, setProfile] = useState<User | null>(null);
  const [editing, setEditing] = useState<User | null>(null);
  const add = useModal();

  // run performs a change, then shows the new list or the hub's refusal.
  const run = async (action: () => Promise<unknown>) => {
    setError("");
    try {
      await action();
    } catch (err) {
      setError(errorMessage(err));
    }
    reload();
  };

  return (
    <>
      <div className="panel-head">
        <h3>{t("users.title")}</h3>
        <PlusButton label={t("users.add.title")} triggerRef={add.trigger} onOpen={add.show} />
      </div>
      {users.kind === "loading" && <p>{t("users.loading")}</p>}
      {users.kind === "error" && <Notice kind="error">{t("users.loadFailed", { message: users.message })}</Notice>}
      {error && <Notice kind="error">{error}</Notice>}
      {users.kind === "ready" && (
        <Table
          rows={users.items}
          rowKey={(u) => u.username}
          columns={[
            {
              key: "user",
              header: t("users.col.user"),
              render: (u) => {
                const name = displayName(u, u.username);
                const initials = name === u.username ? u.username.slice(0, 2) : name.split(/\s+/).map((w) => w.charAt(0)).join("").slice(0, 2);
                return (
                  <span className="user-cell">
                    <Avatar size="sm" initials={initials} src={u.has_picture ? userPictureUrl(u.username, u.picture_version) : undefined} />
                    <span>
                      {name}
                      {u.username === self && t("users.you")}
                      {name !== u.username && <span className="mono muted"> @{u.username}</span>}
                    </span>
                  </span>
                );
              },
            },
            { key: "email", header: t("users.col.email"), className: "wrap", render: (u) => u.email || "–" },
            {
              key: "role",
              header: t("users.col.role"),
              render: (u) => (
                <Select
                  aria-label={t("users.roleOf", { name: u.username })}
                  value={u.role}
                  disabled={u.username === self}
                  onChange={(e) => void run(() => updateUser(u.username, { role: e.target.value as Role }))}
                >
                  <RoleOptions roles={roles} current={u.role} />
                </Select>
              ),
            },
            {
              key: "status",
              header: t("users.col.status"),
              render: (u) => (
                <StatusBadge state={u.disabled ? "disabled" : "active"}>
                  {u.disabled ? t("users.status.disabled") : t("users.status.active")}
                </StatusBadge>
              ),
            },
            {
              key: "twoFactor",
              header: t("users.col.twoFactor"),
              render: (u) => (
                <StatusBadge state={u.two_factor ? "on" : "off"}>
                  {u.two_factor ? t("users.twoFactor.on") : t("users.twoFactor.off")}
                </StatusBadge>
              ),
            },
            { key: "created", header: t("users.col.created"), render: (u) => formatAgo(u.created_at, undefined, t) },
            {
              key: "actions",
              header: t("users.col.actions"),
              hideHeader: true,
              className: "actions-cell",
              render: (u) => (
                <div className="actions-end">
                  <RowMenu name={u.username}>
                    <Button
                      className="menu-item"
                      disabled={u.username === self}
                      onClick={() => void run(() => updateUser(u.username, { disabled: !u.disabled }))}
                    >
                      {u.disabled ? t("users.enable") : t("users.disable")}
                    </Button>
                    <ConfirmButton
                      danger={false}
                      className="menu-item"
                      disabled={u.username === self || u.disabled}
                      label={t("users.resetPassword")}
                      message={t("users.confirmResetPassword", { name: u.username })}
                      confirmLabel={t("users.confirm.resetPassword")}
                      onConfirm={() => void run(async () => setReset(await createReset(u.username)))}
                    />
                    {u.two_factor && u.username !== self && (
                      <ConfirmButton
                        className="menu-item"
                        label={t("users.resetTwoFactor")}
                        message={t("users.confirmResetTwoFactor", { name: u.username })}
                        confirmLabel={t("users.confirm.resetTwoFactor")}
                        onConfirm={() => void run(() => resetUserTwoFactor(u.username))}
                      />
                    )}
                    <Button className="menu-item" onClick={() => setProfile(u)}>
                      {t("users.profile.view")}
                    </Button>
                    <Button className="menu-item" onClick={() => setEditing(u)}>
                      {t("users.profile.edit")}
                    </Button>
                  </RowMenu>
                  <ConfirmButton
                    className="icon-btn"
                    icon={icons.trash}
                    label={t("users.deleteNamed", { name: u.username })}
                    title={t("users.delete")}
                    disabled={u.username === self}
                    message={t("users.confirmDelete", { name: u.username })}
                    confirmLabel={t("users.confirm.delete")}
                    onConfirm={() => void run(() => deleteUser(u.username))}
                  />
                </div>
              ),
            },
          ]}
        />
      )}
      {reset && <ResetLink reset={reset} onClose={() => setReset(null)} />}
      {profile && <ProfileDialog user={profile} onClose={() => setProfile(null)} />}
      {editing && (
        <EditProfileDialog
          user={editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            reload();
          }}
        />
      )}
      {add.open && (
        <NewUserForm
          roles={roles}
          onCreated={() => {
            add.hide();
            reload();
          }}
          onCancel={add.hide}
        />
      )}
    </>
  );
}
