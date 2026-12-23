import { useT } from "../i18n";
import { canOpen } from "../access";
import type { Session } from "../session";
import { AccountMenu } from "./AccountMenu";
import { MeshPill } from "./MeshPill";

// The raccord of the notch: a concave curve that joins the island to the top
// edge of the page.
function Fillet({ side }: { side: "left" | "right" }) {
  return (
    <svg className={`notch-fillet ${side}`} viewBox="0 0 28 28" fill="none" aria-hidden="true" focusable="false">
      {side === "left" ? (
        <>
          <path d="M28 0H0C15.464 0 28 12.536 28 28V0Z" fill="currentColor" />
          <path d="M0 0.5C15.188 0.5 27.5 12.812 27.5 28" stroke="var(--line)" strokeWidth="1" />
        </>
      ) : (
        <>
          <path d="M0 0H28C12.536 0 0 12.536 0 28V0Z" fill="currentColor" />
          <path d="M28 0.5C12.812 0.5 0.5 12.812 0.5 28" stroke="var(--line)" strokeWidth="1" />
        </>
      )}
    </svg>
  );
}

// Notch is the top island: the brand, the connection and online-count pill, and
// the account menu (account page, Settings, sign out).
export function Notch({ user, signOut }: Pick<Session, "user" | "signOut">) {
  const t = useT();
  return (
    <header className="top-header">
      <div className="top-frame-line" />
      <div className="notch-wrapper">
        <div className="notch-shell">
          <Fillet side="left" />
          <div className="organic-notch">
            <a className="brand-group" href="#/" aria-label={t("app.brand")}>
              <span className="brand-mark" aria-hidden="true">
                <svg width="18" height="18" viewBox="0 0 28 28" fill="none">
                  <polygon points="14,2.5 24,8.25 24,19.75 14,25.5 4,19.75 4,8.25" stroke="currentColor" strokeWidth="1.5" strokeOpacity="0.35" />
                  <path d="M14 6.2L16.3 11.7L21.8 14L16.3 16.3L14 21.8L11.7 16.3L6.2 14L11.7 11.7L14 6.2Z" fill="currentColor" fillOpacity="0.16" stroke="currentColor" strokeWidth="1.55" strokeLinejoin="round" />
                  <circle cx="14" cy="14" r="1.8" fill="currentColor" />
                </svg>
              </span>
              <span className="brand-name">{t("app.brand").toUpperCase()}</span>
            </a>
            {canOpen(user, "nodes") && <MeshPill />}
            <AccountMenu user={user} signOut={signOut} />
          </div>
          <Fillet side="right" />
        </div>
      </div>
    </header>
  );
}
