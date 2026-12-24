import { lazy, Suspense } from "react";
import { AuthFrame, AuthGate } from "./auth";
import { DatabaseBanner } from "./DatabaseBanner";
import { LiveProvider } from "./live";
import { ResetPage } from "./ResetPage";
import { useRoute } from "./route";
import { Shell } from "./chrome";
import { useDisplayZone } from "./time";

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
            <Shell {...session} />
          </LiveProvider>
        )}
      </AuthGate>
    </>
  );
}
