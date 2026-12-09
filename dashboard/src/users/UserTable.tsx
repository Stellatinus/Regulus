import { useCallback, useState } from "react";
import { createReset, deleteUser, fetchUsers, resetUserTwoFactor, updateUser, type PasswordReset, type Role, type RoleInfo, type User } from "../api";
import { formatAgo } from "../format";
import { useT } from "../i18n";
import { Button, ConfirmButton, Modal, Notice, RowActions, StatusBadge, useModal, Select } from "../components";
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

export function UserTable({ self, roles }: { self: string; roles: RoleInfo[] }) {
  const t = useT();
  const load = useCallback((signal: AbortSignal) => fetchUsers(signal), []);
  const [users, reload] = useApiList<User>(load);
  const [error, setError] = useState("");
  const [reset, setReset] = useState<PasswordReset | null>(null);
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
        <table className="cards">
          <thead>
            <tr>
              <th>{t("users.col.user")}</th>
              <th>{t("users.col.role")}</th>
              <th>{t("users.col.status")}</th>
              <th>{t("users.col.twoFactor")}</th>
              <th>{t("users.col.created")}</th>
              <th>
                <span className="visually-hidden">{t("users.col.actions")}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {users.items.map((u) => (
              <tr key={u.username}>
                <td data-label={t("users.col.user")}>
                  <span>
                    {u.username}
                    {u.username === self && t("users.you")}
                  </span>
                </td>
                <td data-label={t("users.col.role")}>
                  <Select
                    aria-label={t("users.roleOf", { name: u.username })}
                    value={u.role}
                    disabled={u.username === self}
                    onChange={(e) => void run(() => updateUser(u.username, { role: e.target.value as Role }))}
                  >
                    <RoleOptions roles={roles} current={u.role} />
                  </Select>
                </td>
                <td data-label={t("users.col.status")}>
                  <StatusBadge state={u.disabled ? "disabled" : "active"}>
                    {u.disabled ? t("users.status.disabled") : t("users.status.active")}
                  </StatusBadge>
                </td>
                <td data-label={t("users.col.twoFactor")}>
                  <StatusBadge state={u.two_factor ? "on" : "off"}>
                    {u.two_factor ? t("users.twoFactor.on") : t("users.twoFactor.off")}
                  </StatusBadge>
                </td>
                <td data-label={t("users.col.created")}>{formatAgo(u.created_at, undefined, t)}</td>
                <td>
                  <RowActions name={u.username}>
                    <Button
                      disabled={u.username === self}
                      onClick={() => void run(() => updateUser(u.username, { disabled: !u.disabled }))}
                    >
                      {u.disabled ? t("users.enable", { name: u.username }) : t("users.disable", { name: u.username })}
                    </Button>
                    <ConfirmButton
                      danger={false}
                      disabled={u.username === self || u.disabled}
                      label={t("users.resetPassword", { name: u.username })}
                      message={t("users.confirmResetPassword", { name: u.username })}
                      confirmLabel={t("users.confirm.resetPassword")}
                      onConfirm={() => void run(async () => setReset(await createReset(u.username)))}
                    />
                    {u.two_factor && u.username !== self && (
                      <ConfirmButton
                        label={t("users.resetTwoFactor", { name: u.username })}
                        message={t("users.confirmResetTwoFactor", { name: u.username })}
                        confirmLabel={t("users.confirm.resetTwoFactor")}
                        onConfirm={() => void run(() => resetUserTwoFactor(u.username))}
                      />
                    )}
                    <ConfirmButton
                      disabled={u.username === self}
                      label={t("users.delete", { name: u.username })}
                      message={t("users.confirmDelete", { name: u.username })}
                      confirmLabel={t("users.confirm.delete")}
                      onConfirm={() => void run(() => deleteUser(u.username))}
                    />
                  </RowActions>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {reset && <ResetLink reset={reset} onClose={() => setReset(null)} />}
      {add.open && (
        <Modal labelId="new-user-title" onClose={add.hide}>
          <NewUserForm
            roles={roles}
            onCreated={() => {
              add.hide();
              reload();
            }}
            onCancel={add.hide}
          />
        </Modal>
      )}
    </>
  );
}
