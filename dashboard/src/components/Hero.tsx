import type { ReactNode } from "react";

// WelcomeHero is the head of the dashboard (V4 .dash-welcome): a small badge,
// a greeting, a line under it and the actions at the right.
export function WelcomeHero({ badge, title, subtitle, actions }: { badge?: ReactNode; title: ReactNode; subtitle?: ReactNode; actions?: ReactNode }) {
  return (
    <section className="welcome-hero">
      <div>
        {badge && <span className="welcome-badge">{badge}</span>}
        <h1 className="welcome-title">{title}</h1>
        {subtitle && <p className="welcome-sub">{subtitle}</p>}
      </div>
      {actions && <div className="welcome-actions">{actions}</div>}
    </section>
  );
}
