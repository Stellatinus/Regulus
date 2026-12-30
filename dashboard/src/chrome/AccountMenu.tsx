import { useEffect, useRef, useState } from "react";
import { displayName, fetchProfile, pictureUrl, PROFILE_CHANGED_EVENT, type Profile } from "../api";
import { useT } from "../i18n";
import type { Session } from "../session";
import { Avatar, Button, icons, StatusBadge } from "../components";
import { setDisplayZone } from "../time";

export function AccountMenu({ user, signOut }: Pick<Session, "user" | "signOut">) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const wrapper = useRef<HTMLDivElement>(null);
  // The name and the picture of the account (#900). Without them, or while
  // they load, the menu shows the username and its first letters, as before.
  const [profile, setProfile] = useState<Profile | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    const load = () =>
      fetchProfile(controller.signal).then(
        (p) => {
          setProfile(p);
          setDisplayZone(p.timezone || p.browser_timezone || "");
        },
        () => undefined,
      );
    void load();
    window.addEventListener(PROFILE_CHANGED_EVENT, load);
    return () => {
      controller.abort();
      setDisplayZone("");
      window.removeEventListener(PROFILE_CHANGED_EVENT, load);
    };
  }, [user.username]);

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

  const name = displayName(profile, user.username);
  const initials = (profile?.first_name || profile?.last_name ? [profile.first_name, profile.last_name].filter(Boolean).map((n) => n.charAt(0)).join("").slice(0, 2) : user.username.slice(0, 2));
  const picture = profile?.has_picture ? pictureUrl(profile.picture_version) : undefined;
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
            <div className="account-card-title">
              {name}
              {name !== user.username && <div className="account-card-handle mono muted">@{user.username}</div>}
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
