import type { User } from "../api";
import { Avatar } from "../components";
import { useT } from "../i18n";
import { displayName, initialsOf, pictureOf, useProfile } from "../profiles";

// AccountCell is the first column of Admin, Accounts: the picture, the name of
// the profile and, under it, the username, which stays the handle (#900). An
// account with no name shows the username alone.
export function AccountCell({ user, self }: { user: User; self: boolean }) {
  const t = useT();
  const profile = useProfile(user.username, false);
  const name = displayName(user.username, profile);
  const named = name !== user.username;
  return (
    <span className="account-cell">
      <Avatar size="sm" initials={named ? initialsOf(name) : user.username.slice(0, 2)} src={pictureOf(user.username, profile, false)} />
      <span className="account-cell-names">
        <span>
          {name}
          {self && t("users.you")}
        </span>
        {named && <span className="account-cell-handle mono">@{user.username}</span>}
      </span>
    </span>
  );
}

// EmailCell is the email of the profile, only for those who hold users.manage:
// the Accounts table is theirs, and the hub refuses the route to anyone else.
export function EmailCell({ user }: { user: User }) {
  const t = useT();
  const profile = useProfile(user.username, false);
  return <span>{profile?.email || t("users.profile.none")}</span>;
}
