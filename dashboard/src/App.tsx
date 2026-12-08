import { AuthFrame, AuthGate } from "./AuthGate";
import { DatabaseBanner } from "./DatabaseBanner";
import { LiveProvider } from "./live";
import { ResetPage } from "./ResetPage";
import { useRoute } from "./route";
import { Shell } from "./chrome";

export function App() {
  // A reset link works without a login: the user has lost the password.
  if (useRoute() === "/reset") {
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
