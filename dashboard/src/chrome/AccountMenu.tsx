import { useEffect, useRef, useState } from "react";
import { useT } from "../i18n";
import type { Session } from "../session";
import { Avatar, Button, icons, StatusBadge } from "../components";
import { displayName, initialsOf, pictureOf, useProfile } from "../profiles";

export function AccountMenu({ user, signOut }: Pick<Session, "user" | "signOut">) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const wrapper = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (wrapper.current && !wrapper.current.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    window.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      window.removeEventListener("keydown", onKey);
    };
  }, [open]);

  // The name and the picture of the profile (#864, #900); the username is the
  // handle and is the only thing shown until the profile is read or when it has
  // no name.
  const profile = useProfile(user.username, true);
  const name = displayName(user.username, profile);
  const initials = profile && name !== user.username ? initialsOf(name) : user.username.slice(0, 2);
  const picture = pictureOf(user.username, profile, true);
  return (
    <div className="account-wrapper" ref={wrapper}>
      <Button className="account-btn" aria-haspopup="true" aria-expanded={open} aria-label={t("nav.accountOf", { name, role: user.role })} onClick={() => setOpen((v) => !v)}>
        <Avatar size="sm" initials={initials} src={picture} />
        <span className="account-meta">
          <span className="account-name">{name}</span>
          <span className="account-role">{user.role}</span>
        </span>
        <span className="account-chevron">{icons.chevron}</span>
      </Button>
      <div className={`floating-menu account-dropdown${open ? " open" : ""}`} role="menu" aria-hidden={!open}>
        <div className="account-card">
          <div className="account-card-top">
            <Avatar size="sm" initials={initials} src={picture} />
            <div>
              <div className="account-card-title">{name}</div>
              {name !== user.username && <div className="account-card-handle mono">@{user.username}</div>}
            </div>
          </div>
          <div className="account-card-badge-row">
            <span>{t("shell.accessLevel")}</span>
            <StatusBadge variant="pill" tone="mesh">{user.role}</StatusBadge>
          </div>
        </div>
        <a className="menu-item" role="menuitem" href="#/settings" tabIndex={open ? 0 : -1} onClick={() => setOpen(false)}>
          {icons.settings}
          <span>{t("nav.settings")}</span>
        </a>
        <div className="menu-divider" />
        <Button className="menu-item danger" role="menuitem" tabIndex={open ? 0 : -1} onClick={() => void signOut()}>
          {icons.logout}
          <span>{t("nav.signOut")}</span>
        </Button>
      </div>
    </div>
  );
}
