import { useCallback, useEffect, useState, type ReactNode } from "react";
import { fetchMe, logout, TWO_FACTOR_REQUIRED_EVENT, type LoginResult, type Me, type User } from "../api";
import { Button, Notice } from "../components";
import { useT } from "../i18n";
import { SessionContext, type Session } from "../session";
import { clearSessionCache, isUnreachableError, markRestoredFromCache, readSessionCache, writeSessionCache } from "../sessionCache";
import { AuthFrame } from "./AuthFrame";
import { LoginForm } from "./LoginForm";
import { SetupForm } from "./SetupForm";
import { StepUp } from "./StepUp";
import { TwoFactor } from "./twoFactor/TwoFactor";

type State =
  | { kind: "loading" }
  | { kind: "error"; message: string }
  | { kind: "setup" }
  // passkeys: the hub has a public URL, so the form can offer a passkey.
  | { kind: "login"; passkeys: boolean }
  // mustEnroll: the hub requires two-factor authentication and the user has
  // not set it up, so nothing else works yet. recoveryLeft is set when the
  // user signed in with a recovery code.
  | { kind: "ready"; user: User; mustEnroll: boolean; stepUpMaxSeconds: number; recoveryLeft?: number };

const stateOf = (me: Me): State => {
  if (me.user) {
    return {
      kind: "ready",
      user: me.user,
      mustEnroll: me.two_factor_setup_required === true,
      stepUpMaxSeconds: me.step_up_max_seconds ?? 300,
    };
  }
  if (me.setup_required) return { kind: "setup" };
  return { kind: "login", passkeys: me.passkeys_available === true };
};

// AuthGate shows the first-run setup or the login page until there is a
// session, then renders children.
export function AuthGate({ children }: { children: (session: Session) => ReactNode }) {
  const t = useT();
  const [state, setState] = useState<State>({ kind: "loading" });
  // Kept aside so that a session that ends still offers the passkey button.
  const [passkeysOn, setPasskeysOn] = useState(false);
  const expired = useCallback(() => {
    clearSessionCache();
    setState({ kind: "login", passkeys: passkeysOn });
  }, [passkeysOn]);

  // loadMe asks who is signed in, for the start and after a login (to learn
  // whether the user still has to set up two-factor authentication).
  const loadMe = useCallback((signal?: AbortSignal, keep?: Pick<Extract<State, { kind: "ready" }>, "recoveryLeft">) => {
    fetchMe(signal).then(
      (me) => {
        const next = stateOf(me);
        if (next.kind === "ready") writeSessionCache("me", me);
        else clearSessionCache();
        if (next.kind === "login") setPasskeysOn(next.passkeys);
        setState(next.kind === "ready" && keep ? { ...next, ...keep } : next);
      },
      (err: unknown) => {
        if (signal?.aborted) return;
        if (isUnreachableError(err)) {
          const cached = readSessionCache<Me>("me");
          if (cached?.user) {
            markRestoredFromCache();
            const next = stateOf(cached);
            setState(next.kind === "ready" && keep ? { ...next, ...keep } : next);
            return;
          }
        }
        setState({ kind: "error", message: err instanceof Error ? err.message : String(err) });
      },
    );
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    loadMe(controller.signal);
    return () => controller.abort();
  }, [loadMe]);

  // The hub can start requiring two-factor while someone is signed in.
  useEffect(() => {
    const onRequired = () => loadMe();
    window.addEventListener(TWO_FACTOR_REQUIRED_EVENT, onRequired);
    return () => window.removeEventListener(TWO_FACTOR_REQUIRED_EVENT, onRequired);
  }, [loadMe]);

  const signedIn = (result: LoginResult) =>
    loadMe(undefined, result.recovery_code_used ? { recoveryLeft: result.recovery_codes_left ?? 0 } : undefined);

  switch (state.kind) {
    case "loading":
      return <AuthFrame><p>{t("auth.loading")}</p></AuthFrame>;
    case "error":
      return <AuthFrame><Notice kind="error">{t("auth.unreachable", { message: state.message })}</Notice></AuthFrame>;
    case "setup":
      return <AuthFrame><SetupForm onDone={signedIn} /></AuthFrame>;
    case "login":
      return <AuthFrame><LoginForm passkeys={state.passkeys} onDone={signedIn} /></AuthFrame>;
    case "ready": {
      const session: Session = {
        user: state.user,
        signOut: async () => {
          try {
            await logout();
          } finally {
            clearSessionCache();
            setState({ kind: "login", passkeys: passkeysOn });
          }
        },
        expired,
      };
      if (state.mustEnroll) {
        return (
          <SessionContext value={session}>
            <AuthFrame>
              <h2>{t("auth.enroll.title")}</h2>
              <p>{t("auth.enroll.intro")}</p>
              <TwoFactor onChange={() => loadMe()} />
              <p>
                <Button onClick={() => void session.signOut()}>
                  {t("auth.signOut")}
                </Button>
              </p>
            </AuthFrame>
          </SessionContext>
        );
      }
      return (
        <SessionContext value={session}>
          {state.recoveryLeft !== undefined && (
            <RecoveryNotice
              left={state.recoveryLeft}
              onClose={() =>
                setState({
                  kind: "ready",
                  user: state.user,
                  mustEnroll: false,
                  stepUpMaxSeconds: state.stepUpMaxSeconds,
                })
              }
            />
          )}
          {children(session)}
          <StepUp
            twoFactor={state.user.two_factor}
            stepUpMaxSeconds={state.stepUpMaxSeconds}
          />
        </SessionContext>
      );
    }
  }
}

// RecoveryNotice warns that a recovery code was used and how many are left.
function RecoveryNotice({ left, onClose }: { left: number; onClose: () => void }) {
  const t = useT();
  return (
    <p role="status" className="note warn">
      {t(left === 1 ? "auth.recovery.one" : "auth.recovery.many", { count: left })}{" "}
      <Button onClick={onClose}>{t("auth.recovery.dismiss")}</Button>
    </p>
  );
}
