import type { ReactNode } from "react";

// Avatar is a round picture or the initials of a person, with the gradient
// ring of design V4 (.profile-avatar-xl). Without `src` it shows `initials`.
// `size="sm"` is the small round one of the notch, the account menu and the
// Accounts table (.account-avatar): it has no ring and is hidden from screen
// readers unless it has an `alt`, since the name always sits beside it.
export function Avatar({ initials, src, alt = "", size = "xl" }: { initials: string; src?: string; alt?: string; size?: "xl" | "sm" }) {
  if (size === "sm") {
    return (
      <span className="account-avatar" aria-hidden={alt ? undefined : true}>
        {src ? <img src={src} alt={alt} /> : initials}
      </span>
    );
  }
  return (
    <div className="avatar-xl-wrap">
      <div className="avatar-xl">{src ? <img src={src} alt={alt} /> : initials}</div>
    </div>
  );
}

// ProfileHero is the head of the personal settings (V4 .settings-hero-profile):
// the avatar, a name with a badge, a line under it and the actions at the right.
export function ProfileHero({
  avatar,
  name,
  badge,
  line,
  note,
  actions,
}: {
  avatar: ReactNode;
  name: ReactNode;
  badge?: ReactNode;
  line?: ReactNode;
  note?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <section className="profile-hero">
      <div className="profile-hero-who">
        {avatar}
        <div>
          <div className="profile-hero-name">
            <h2>{name}</h2>
            {badge}
          </div>
          {line && <div className="profile-hero-line mono">{line}</div>}
          {note && <div className="profile-hero-note">{note}</div>}
        </div>
      </div>
      {actions && <div className="profile-hero-actions">{actions}</div>}
    </section>
  );
}
