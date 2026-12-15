import { useCallback, useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import {
  ApiError,
  apiErrorText,
  beginPasskeyLogin,
  fetchMe,
  finishPasskeyLogin,
  isPending,
  login,
  loginTwoFactor,
  logout,
  setupAdmin,
  TWO_FACTOR_REQUIRED_EVENT,
  type LoginResult,
  type Me,
  type User,
} from "./api";
import { forgetLast, recallLast } from "./lastData";
import { dropProfiles } from "./profiles";
import { useT, type MessageKey } from "./i18n";
import { SessionContext, type Session } from "./session";
import { StepUp } from "./StepUp";
import { TwoFactor } from "./TwoFactor";
import { Button, Hint, Notice, Field, Input } from "./components";
import { getPasskey, PasskeyUnsupportedError } from "./passkeys";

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

// forgetAccount drops what the dashboard kept about the account that is going:
// the last answers of the session (#903) and its profiles (#900).
function forgetAccount() {
  forgetLast();
  dropProfiles();
}

// How long to wait before asking the hub again when it did not answer and the
// last answer of the session is shown (#903).
const RETRY_MS = 5000;

// AuthGate shows the first-run setup or the login page until there is a
// session, then renders children.
export function AuthGate({ children }: { children: (session: Session) => ReactNode }) {
  const t = useT();
  const [state, setState] = useState<State>({ kind: "loading" });
  // Kept aside so that a session that ends still offers the passkey button.
  const [passkeysOn, setPasskeysOn] = useState(false);
  const expired = useCallback(() => {
    forgetAccount();
    setState({ kind: "login", passkeys: passkeysOn });
  }, [passkeysOn]);
  const retryTimer = useRef<number | undefined>(undefined);
  // Counts the asks to the hub made again because it did not answer (#903).
  const [again, setAgain] = useState(0);

  // loadMe asks who is signed in, for the start and after a login (to learn
  // whether the user still has to set up two-factor authentication).
  const loadMe = useCallback((signal?: AbortSignal, keep?: Pick<Extract<State, { kind: "ready" }>, "recoveryLeft">) => {
    fetchMe(signal).then(
      (me) => {
        const next = stateOf(me);
        if (next.kind === "login") setPasskeysOn(next.passkeys);
        if (next.kind !== "ready") forgetAccount();
        setState(next.kind === "ready" && keep ? { ...next, ...keep } : next);
      },
      (err: unknown) => {
        if (signal?.aborted) return;
        // A reload while the hub is down: who was signed in, from the last answer of the session, marked old by the notice of the shell; the hub is asked again until it answers (#903). A refusal of the hub (4xx) is never replaced by the copy.
        const last = !(err instanceof ApiError) || err.status === 0 || err.status >= 500 ? recallLast<Me>("me") : undefined;
        if (last?.user) {
          setState(stateOf(last));
          retryTimer.current = window.setTimeout(() => setAgain((n) => n + 1), RETRY_MS);
          return;
        }
        setState({ kind: "error", message: err instanceof Error ? err.message : String(err) });
      },
    );
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    loadMe(controller.signal);
    return () => {
      controller.abort();
      window.clearTimeout(retryTimer.current);
    };
  }, [loadMe, again]);

  // The hub can start requiring two-factor while someone is signed in.
  useEffect(() => {
    const onRequired = () => loadMe();
    window.addEventListener(TWO_FACTOR_REQUIRED_EVENT, onRequired);
    return () => window.removeEventListener(TWO_FACTOR_REQUIRED_EVENT, onRequired);
  }, [loadMe]);

  const signedIn = (result: LoginResult) => {
    forgetAccount(); // nothing of the account before this one is kept
    loadMe(undefined, result.recovery_code_used ? { recoveryLeft: result.recovery_codes_left ?? 0 } : undefined);
  };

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
            forgetAccount();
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

// AuthForm names the form an answer belongs to: the same status means
// different things on each.
type AuthForm = "login" | "code" | "setup";

type Translate = (key: MessageKey, params?: Record<string, string | number>) => string;

// BUSY_RETRIES is how many times a form tries again by itself when the hub
// answers 503 (too many passwords being checked at once).
export const BUSY_RETRIES = 3;
const BUSY_WAIT_SECONDS = 5;

// authErrorText turns what a sign-in, code or setup request failed with into
// a sentence in the user's language. The hub's English text is shown only
// for answers without a key of their own (a 400 on input the hub refused).
export function authErrorText(t: Translate, form: AuthForm, err: unknown): string {
  if (!(err instanceof ApiError)) return apiErrorText(t, err);
  switch (err.status) {
    case 401:
      if (form === "code") return t(err.code === "login_expired" ? "auth.error.expired" : "auth.error.code");
      return t("auth.error.credentials");
    case 403:
      if (form === "setup") return t("auth.error.setupToken");
      if (form === "login" && err.code === "passkey_required") return t("auth.error.passkeyRequired");
      break;
    case 409:
      if (form === "setup") return t("auth.error.setupDone");
      break;
    case 429: {
      if (err.retryAfter === undefined) return t("auth.error.tooManyLater");
      const minutes = Math.max(1, Math.ceil(err.retryAfter / 60));
      return t(minutes === 1 ? "auth.error.tooManyOne" : "auth.error.tooMany", { minutes });
    }
    case 503:
      return t("auth.error.busyGaveUp");
  }
  return apiErrorText(t, err);
}

// useSubmit runs a form's request. A 503 (the hub is busy checking passwords)
// is tried again by itself after Retry-After seconds, up to BUSY_RETRIES
// times, with a note in the meantime; every other failure is shown at once.
function useSubmit<T>(form: AuthForm, action: () => Promise<T>, onDone: (result: T) => void) {
  const t = useT();
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);

  const attempt = (run: () => Promise<T>, retriesLeft: number) => {
    run().then(
      (result) => {
        // The form may stay on screen (a login that asks for a code, then
        // Back): it must be usable again.
        setBusy(false);
        setError(null);
        onDone(result);
      },
      (err: unknown) => {
        if (err instanceof ApiError && err.status === 503 && retriesLeft > 0) {
          const seconds = err.retryAfter ?? BUSY_WAIT_SECONDS;
          setError(t("auth.error.busy", { seconds }));
          timer.current = setTimeout(() => attempt(run, retriesLeft - 1), seconds * 1000);
          return;
        }
        setError(authErrorText(t, form, err));
        setBusy(false);
      },
    );
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    clearTimeout(timer.current);
    setBusy(true);
    setError(null);
    attempt(action, BUSY_RETRIES);
  };
  return { error, busy, submit };
}

function LoginForm({ onDone, passkeys }: { onDone: (result: LoginResult) => void; passkeys: boolean }) {
  const t = useT();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  // Set once the password was right and the account asks for a code.
  const [pending, setPending] = useState<string | null>(null);
  const [passkeyError, setPasskeyError] = useState<string | null>(null);
  const [passkeyBusy, setPasskeyBusy] = useState(false);

  // withPasskey signs in with a discoverable credential: no username is typed.
  const withPasskey = async () => {
    setPasskeyError(null);
    setPasskeyBusy(true);
    try {
      const { ceremony, public_key } = await beginPasskeyLogin();
      const credential = await getPasskey(public_key);
      onDone(await finishPasskeyLogin(ceremony, credential));
    } catch (err) {
      setPasskeyError(err instanceof PasskeyUnsupportedError ? t("auth.passkey.unsupported") : apiErrorText(t, err));
    } finally {
      setPasskeyBusy(false);
    }
  };
  const { error, busy, submit } = useSubmit(
    "login",
    () => login(username, password),
    (result) => {
      if (isPending(result)) setPending(result.pending_token);
      else onDone(result);
    },
  );

  if (pending) {
    return <CodeForm pending={pending} onDone={onDone} onBack={() => setPending(null)} />;
  }
  return (
    <form onSubmit={submit} aria-labelledby="login-heading">
      <h2 id="login-heading">{t("auth.login.title")}</h2>
      <Field label={t("auth.login.username")} required>
        <Input value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="username" />
      </Field>
      <Field label={t("auth.login.password")} required>
        <Input
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="current-password"
        />
      </Field>
      {error && <Notice kind="error">{error}</Notice>}
      {passkeyError && <Notice kind="error">{passkeyError}</Notice>}
      <Button type="submit" disabled={busy}>
        {t("auth.login.submit")}
      </Button>
      {passkeys && (
        <>
          <Hint>{t("auth.passkey.or")}</Hint>
          <Button type="button" busy={passkeyBusy} onClick={() => void withPasskey()}>
            {t("auth.passkey.signIn")}
          </Button>
        </>
      )}
      <Hint>{t("auth.login.forgot")}</Hint>
    </form>
  );
}

// CodeForm is the second step of a login: the code of the authenticator app,
// or a recovery code.
function CodeForm({ pending, onDone, onBack }: { pending: string; onDone: (r: LoginResult) => void; onBack: () => void }) {
  const t = useT();
  const [code, setCode] = useState("");
  const { error, busy, submit } = useSubmit("code", () => loginTwoFactor(pending, code), onDone);
  return (
    <form onSubmit={submit} aria-labelledby="code-heading">
      <h2 id="code-heading">{t("auth.code.title")}</h2>
      <Field label={t("auth.code.label")} required>
        <Input
          value={code}
          onChange={(e) => setCode(e.target.value)}
          autoComplete="one-time-code"
          inputMode="text"
          autoFocus
        />
      </Field>
      <Hint>{t("auth.code.hint")}</Hint>
      {error && <Notice kind="error">{error}</Notice>}
      <p className="row-actions">
        <Button type="submit" disabled={busy}>
          {t("auth.code.verify")}
        </Button>
        <Button onClick={onBack}>
          {t("auth.code.back")}
        </Button>
      </p>
    </form>
  );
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

function SetupForm({ onDone }: { onDone: (result: LoginResult) => void }) {
  const t = useT();
  const [token, setToken] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [mismatch, setMismatch] = useState(false);
  const { error, busy, submit } = useSubmit("setup", () => setupAdmin(token.trim(), username, password), onDone);

  const onSubmit = (e: FormEvent) => {
    if (password !== confirm) {
      e.preventDefault();
      setMismatch(true);
      return;
    }
    setMismatch(false);
    submit(e);
  };

  return (
    <form onSubmit={onSubmit} aria-labelledby="setup-heading">
      <h2 id="setup-heading">{t("auth.setup.title")}</h2>
      <p>{t("auth.setup.intro")}</p>
      <Field label={t("auth.setup.token")} required>
        <Input value={token} onChange={(e) => setToken(e.target.value)} autoComplete="off" />
      </Field>
      <Field label={t("auth.setup.username")} required>
        <Input value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="username" />
      </Field>
      <Field label={t("auth.setup.password")} required>
        <Input
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="new-password"
          minLength={10}
        />
      </Field>
      <Field label={t("auth.setup.repeat")} required>
        <Input
          type="password"
          value={confirm}
          onChange={(e) => setConfirm(e.target.value)}
          autoComplete="new-password"
        />
      </Field>
      {mismatch && <Notice kind="error">{t("auth.passwordsMismatch")}</Notice>}
      {error && <Notice kind="error">{error}</Notice>}
      <Button type="submit" disabled={busy}>
        {t("auth.setup.submit")}
      </Button>
    </form>
  );
}
