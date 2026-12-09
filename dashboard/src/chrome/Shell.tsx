import { Suspense } from "react";
import { useRoute } from "../route";
import { AgentsProvider } from "../agents";
import { CertificateBanner } from "../CertificateBanner";
import { useT } from "../i18n";
import type { Session } from "../session";
import { Notice } from "../components";
import { AdminTabs } from "./AdminTabs";
import { Dock } from "./Dock";
import { Notch } from "./Notch";
import { Page } from "./Page";
import { StaleNotice } from "./StaleNotice";

// Shell is the frame of the signed-in dashboard: the notch on top (brand,
// online count, live state, settings, account), the current page, and the dock
// at the bottom with the sections.
export function Shell({ user, signOut }: Session) {
  const t = useT();
  const route = useRoute();
  const admin = route === "/users";
  return (
    <AgentsProvider>
      <Notch user={user} signOut={signOut} />
      <main className="main-container">
        <CertificateBanner />
        <StaleNotice />
        {admin && <AdminTabs user={user} />}
        <Suspense fallback={<Notice kind="success">{t("auth.loading")}</Notice>}>
          <Page route={route} user={user} />
        </Suspense>
      </main>
      <Dock user={user} route={route} />
    </AgentsProvider>
  );
}
