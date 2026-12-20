import { lazy, Suspense } from "react";
import { AuthFrame, AuthGate } from "./AuthGate";
import { DatabaseBanner } from "./DatabaseBanner";
import { LiveProvider } from "./live";
import { ResetPage } from "./ResetPage";
import { useRoute } from "./route";
import { Shell } from "./chrome";

const ComponentsGallery = import.meta.env.DEV ? lazy(() => import("./components/Gallery")) : null;

export function App() {
  const route = useRoute();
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
