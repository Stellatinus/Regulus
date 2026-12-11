import { useCallback } from "react";
import { fetchRoles, can, type RoleList } from "../api";
import { RolesPanel } from "../RolesPanel";
import { useT } from "../i18n";
import { useSession } from "../session";
import { Notice } from "../components";
import { useApiList } from "../useApiList";
import { Audit } from "./Audit";
import { Security } from "./Security";
import { UserTable } from "./UserTable";

// UsersPage is where accounts, roles, security settings and the audit log are
// managed; each part shows to those who hold its permission (users.manage,
// roles.manage, audit.read). The Admin section shows one part per tab
// ("accounts", "roles", "security", "activity"); without a part the page holds
// all of them.
export type UsersPart = "all" | "accounts" | "roles" | "security" | "activity";

export function UsersPage({ part = "all" }: { part?: UsersPart }) {
  const t = useT();
  const session = useSession();
  const user = session?.user;
  const manageUsers = can(user, "users.manage");
  const manageRoles = can(user, "roles.manage");
  const readAudit = can(user, "audit.read");
  if (!user || !(manageUsers || manageRoles || readAudit)) {
    return (
      <section aria-labelledby="users-heading">
        <h2 id="users-heading">{t("users.title")}</h2>
        <Notice kind="error">{t("users.notAllowed")}</Notice>
      </section>
    );
  }
  const accounts = part === "all" || part === "accounts";
  const roles = part === "all" || part === "roles";
  const security = part === "all" || part === "security";
  const activity = part === "all" || part === "activity";
  // The Admin tabs above the page already name it: a heading here would repeat
  // the tab and take space. The section keeps the name for screen readers.
  // "Users" is the heading of the table inside the accounts part (#514).
  const heading =
    part === "roles"
      ? t("users.tab.roles")
      : part === "security"
        ? t("users.tab.security")
        : part === "activity"
          ? t("users.tab.activity")
          : part === "accounts"
            ? t("users.tab.accounts")
            : t("users.title");
  return (
    <section aria-label={heading}>
      {((accounts && manageUsers) || (roles && manageRoles) || (security && manageUsers)) && (
        <Accounts
          self={user.username}
          manageUsers={manageUsers && accounts}
          manageRoles={manageRoles && roles}
          manageSecurity={manageUsers && security}
        />
      )}
      {activity && readAudit && <Audit />}
    </section>
  );
}

// Accounts loads the roles once for the account table, the new account form,
// the roles panel and the security policy.
function Accounts({
  self,
  manageUsers,
  manageRoles,
  manageSecurity,
}: {
  self: string;
  manageUsers: boolean;
  manageRoles: boolean;
  manageSecurity: boolean;
}) {
  const t = useT();
  // The list state holds one item: the roles with the permission catalogue.
  const load = useCallback(async (signal: AbortSignal) => [await fetchRoles(signal)], []);
  const [loaded, reload] = useApiList<RoleList>(load);
  const list = loaded.kind === "ready" ? loaded.items[0] : undefined;
  return (
    <>
      {loaded.kind === "error" && <Notice kind="error">{t("users.rolesLoadFailed", { message: loaded.message })}</Notice>}
      {manageUsers && <UserTable self={self} roles={list?.roles ?? []} />}
      {manageRoles && list && <RolesPanel roles={list.roles} permissions={list.permissions} onChanged={reload} />}
      {manageSecurity && <Security roles={list?.roles ?? []} />}
    </>
  );
}
