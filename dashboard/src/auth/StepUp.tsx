import {
  useEffect,
  useRef,
  useState,
  type FormEvent,
  type KeyboardEvent,
} from "react";
import {
  ApiError,
  CODE_REQUIRED,
  reauthenticate,
  setReauthHandler,
} from "../api";
import { useT } from "../i18n";
import { Button, Hint, Layer, Notice, Field, Input, Select } from "../components";

const DURATION_PRESETS = [300, 900, 1800, 3600, 14400, 28800, 43200] as const;

function durationOptions(maxSeconds: number, t: ReturnType<typeof useT>) {
  const labelFor = (secs: number): string => {
    if (secs === 0) return t("auth.stepUp.untilLogout");
    if (secs < 3600) return t("auth.stepUp.minutes", { count: Math.round(secs / 60) });
    return t("auth.stepUp.hours", { count: Math.round(secs / 3600) });
  };
  const values: number[] =
    maxSeconds === 0
      ? [...DURATION_PRESETS, 0]
      : DURATION_PRESETS.filter((v) => v <= maxSeconds);
  if (maxSeconds > 0 && !values.includes(maxSeconds)) values.push(maxSeconds);
  return values.map((v) => ({ value: String(v), label: labelFor(v) }));
}

// StepUp is the dialog of step-up re-authentication (#279, #702). Sensitive
// actions (users, roles, enrollment tokens, updates, terminals...) need a
// recent proof of the password; when the hub answers reauth_required, the API
// client calls the handler registered here, which opens the dialog. On success
// the client repeats the request; Cancel makes it fail with the hub's message.
// Several requests refused together share one dialog.
export function StepUp({
  twoFactor,
  stepUpMaxSeconds = 300,
}: {
  twoFactor: boolean;
  stepUpMaxSeconds?: number;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [selectedDuration, setSelectedDuration] = useState<string | null>(null);
  // The code field shows when the user has two-factor on, or once the hub
  // asked for one (two-factor turned on since the page loaded).
  const [refusedWithoutCode, setRefusedWithoutCode] = useState(false);
  const askCode = twoFactor || refusedWithoutCode;
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const pending = useRef<{
    promise: Promise<boolean>;
    resolve: (ok: boolean) => void;
  } | null>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  // The element that had the focus when the dialog opened gets it back.
  const opener = useRef<HTMLElement | null>(null);
  const showDuration = stepUpMaxSeconds === 0 || stepUpMaxSeconds > 300;
  const duration = selectedDuration ?? String(stepUpMaxSeconds);

  useEffect(() => {
    const remove = setReauthHandler(() => {
      if (pending.current) return pending.current.promise;
      let resolve: (ok: boolean) => void = () => {};
      const promise = new Promise<boolean>((r) => {
        resolve = r;
      });
      pending.current = { promise, resolve };
      opener.current =
        document.activeElement instanceof HTMLElement
          ? document.activeElement
          : null;
      setOpen(true);
      return promise;
    });
    return () => {
      remove();
      pending.current?.resolve(false);
      pending.current = null;
    };
  }, []);

  const finish = (ok: boolean) => {
    pending.current?.resolve(ok);
    pending.current = null;
    setOpen(false);
    setPassword("");
    setCode("");
    setSelectedDuration(null);
    setError(null);
    setBusy(false);
    const back = opener.current;
    opener.current = null;
    if (back?.isConnected) back.focus();
  };

  // Tab and Shift+Tab stay inside the dialog; Escape closes it.
  const keys = (e: KeyboardEvent<HTMLDialogElement>) => {
    if (e.key === "Escape") {
      e.stopPropagation();
      finish(false);
      return;
    }
    if (e.key !== "Tab" || !dialog.current) return;
    const items = Array.from(
      dialog.current.querySelectorAll<HTMLElement>("input, select, button"),
    ).filter((el) => !(el as HTMLInputElement).disabled);
    if (items.length === 0) return;
    const first = items[0];
    const last = items[items.length - 1];
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault();
      first.focus();
    }
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    const secs = Number(duration);
    const opts = showDuration
      ? secs === 0
        ? { until_logout: true }
        : { duration_seconds: secs }
      : undefined;
    reauthenticate(password, askCode ? code.trim() : undefined, opts).then(
      () => finish(true),
      (err: unknown) => {
        setBusy(false);
        setError(
          err instanceof ApiError || err instanceof Error
            ? err.message
            : String(err),
        );
        if (err instanceof ApiError && err.code === CODE_REQUIRED)
          setRefusedWithoutCode(true);
      },
    );
  };

  // A native modal dialog goes in the browser's top layer, above every other
  // element whatever its z-index, and above a modal dialog opened earlier (the
  // store's detail window, for one): a div with a z-index of its own was
  // covered by it, and the password could not be typed.
  useEffect(() => {
    const d = dialog.current;
    if (!open || !d || d.open) return;
    if (typeof d.showModal === "function") d.showModal();
    else d.setAttribute("open", ""); // no top layer to use (an old browser, jsdom)
    d.querySelector<HTMLInputElement>("input")?.focus();
  }, [open]);

  if (!open) return null;
  // In a Layer of its own: a window opened before it (the node window, for the
  // terminal) makes the rest of the page inert, and the dialog must stay usable.
  return (
    <Layer>
      <dialog
        className="modal"
        aria-labelledby="step-up-heading"
        ref={dialog}
        onKeyDown={keys}
        onCancel={(e) => {
          e.preventDefault(); // Escape: finish() closes it
          finish(false);
        }}
      >
        <form onSubmit={submit}>
          <h2 id="step-up-heading">{t("auth.stepUp.title")}</h2>
          <p>{t("auth.stepUp.intro")}</p>
          <Field label={t("auth.stepUp.password")} required>
            <Input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              autoComplete="current-password"
              autoFocus
            />
          </Field>
          {askCode && (
            <>
              <Field label={t("auth.stepUp.code")} required>
                <Input
                  value={code}
                  onChange={(e) => setCode(e.target.value)}
                  autoComplete="one-time-code"
                />
              </Field>
              <Hint>{t("auth.stepUp.codeHint")}</Hint>
            </>
          )}
          {showDuration && (
            <Field label={t("auth.stepUp.duration")}>
              <Select
                value={duration}
                onChange={(e) => setSelectedDuration(e.target.value)}
                options={durationOptions(stepUpMaxSeconds, t)}
              />
            </Field>
          )}
          {error && <Notice kind="error">{error}</Notice>}
          <p className="row-actions">
            <Button variant="primary" type="submit" disabled={busy}>
              {t("auth.stepUp.confirm")}
            </Button>
            <Button onClick={() => finish(false)}>
              {t("auth.stepUp.cancel")}
            </Button>
          </p>
        </form>
      </dialog>
    </Layer>
  );
}
