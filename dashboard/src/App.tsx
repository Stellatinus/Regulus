import { lazy, Suspense, useEffect } from "react";
import { AuthFrame, AuthGate } from "./auth";
import { DatabaseBanner } from "./DatabaseBanner";
import { LiveProvider } from "./live";
import { setPrefsSyncEnabled, syncAccountPreferences } from "./prefsSync";
import { ResetPage } from "./ResetPage";
import { useRoute } from "./route";
import { Shell } from "./chrome";
import { useDisplayZone } from "./time";

function AccountPrefsSync({ username }: { username: string }) {
  useEffect(() => {
    const controller = new AbortController();
    void syncAccountPreferences(controller.signal);
    return () => {
      controller.abort();
      setPrefsSyncEnabled(false);
    };
  }, [username]);
  return null;
}

const ComponentsGallery = import.meta.env.DEV ? lazy(() => import("./components/Gallery")) : null;

export function App() {
  const route = useRoute();
  // Draws the pages again when the account's time zone changes (#865).
  useDisplayZone();
  if (import.meta.env.DEV && ComponentsGallery && route === "/components") {
    return (
      <Suspense fallback={null}>
        <ComponentsGallery />
      </Suspense>
    );
  }
  // A reset link works without a login: the user has lost the password.
  if (route === "/reset") {
    return (
      <>
        <DatabaseBanner />
        <AuthFrame>
          <ResetPage />
        </AuthFrame>
      </>
    );
  }
  return (
    <>
      <DatabaseBanner />
      <AuthGate>
        {(session) => (
          <LiveProvider>
            <AccountPrefsSync username={session.user.username} />
            <Shell {...session} />
          </LiveProvider>
        )}
      </AuthGate>
    </>
  );
}
