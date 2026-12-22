import { useEffect, useRef, useState, type FormEvent } from "react";
import { ApiError } from "../api";
import { useT } from "../i18n";
import { authErrorText, BUSY_RETRIES, type AuthForm } from "./errors";

const BUSY_WAIT_SECONDS = 5;

// useSubmit runs a form's request. A 503 (the hub is busy checking passwords)
// is tried again by itself after Retry-After seconds, up to BUSY_RETRIES
// times, with a note in the meantime; every other failure is shown at once.
export function useSubmit<T>(form: AuthForm, action: () => Promise<T>, onDone: (result: T) => void) {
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
