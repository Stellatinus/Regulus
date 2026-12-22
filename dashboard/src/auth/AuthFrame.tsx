import type { ReactNode } from "react";
import { useT } from "../i18n";

// AuthFrame is the centred card around the setup and login pages.
export function AuthFrame({ children }: { children: ReactNode }) {
  const t = useT();
  return (
    <main className="auth">
      <header>
        <h1>{t("app.brand")}</h1>
        <p>{t("auth.tagline")}</p>
      </header>
      {children}
    </main>
  );
}
