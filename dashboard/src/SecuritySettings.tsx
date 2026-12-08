import { useEffect, useState, type FormEvent } from "react";
import { can, fetchTerminalHTTP, saveTerminalHTTP } from "./api";
import { useT } from "./i18n";
import { useSession } from "./session";
import { Modal } from "./components";
import { errorMessage } from "./useApiList";

// The word to type in the second confirmation.
const CONFIRM_WORD = "HTTP";

// SecuritySettings is the Security category of Settings: choices that trade
// safety for convenience, all off by default. Today it holds one: the terminal
// over plain HTTP. Turning it on asks twice (a warning, then a typed word) and
// then the password (the hub's step-up); turning it off asks nothing.
export function SecuritySettings() {
  const t = useT();
  const session = useSession();
  const canChange = can(session?.user, "users.manage");
  const [on, setOn] = useState<boolean | null>(null);
  const [step, setStep] = useState<0 | 1 | 2>(0);
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    const c = new AbortController();
    fetchTerminalHTTP(c.signal).then(
      (r) => setOn(r.terminal_over_http),
      (err: unknown) => {
        if (!c.signal.aborted) setError(errorMessage(err));
      },
    );
    return () => c.abort();
  }, []);

  const close = () => {
    setStep(0);
    setTyped("");
  };

  const change = async (value: boolean) => {
    setError("");
    setBusy(true);
    try {
      setOn((await saveTerminalHTTP(value)).terminal_over_http);
      close();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (typed.trim().toUpperCase() === CONFIRM_WORD && !busy) void change(true);
  };

  return (
    <section className="panel" aria-labelledby="security-http-heading">
      <h3>{t("settings.security.title")}</h3>
      <p className="hint">{t("settings.security.desc")}</p>
      <h4 id="security-http-heading">{t("settings.security.http.title")}</h4>
      <p>{t("settings.security.http.body")}</p>
      {error && step === 0 && <p role="alert">{error}</p>}
      {on !== null && (
        <>
          <p role="status">
            <strong>{t(on ? "settings.security.http.state.on" : "settings.security.http.state.off")}</strong>
          </p>
          {on && <p className="hint">{t("settings.security.http.warnOn")}</p>}
          {!canChange && <p className="hint">{t("settings.security.http.noPermission")}</p>}
          {on ? (
            <button type="button" disabled={!canChange || busy} onClick={() => void change(false)}>
              {t("settings.security.http.disable")}
            </button>
          ) : (
            <button type="button" className="danger" disabled={!canChange} onClick={() => setStep(1)}>
              {t("settings.security.http.enable")}
            </button>
          )}
        </>
      )}

      {step === 1 && (
        <Modal labelId="http-step1" onClose={close}>
          <h3 id="http-step1">{t("settings.security.http.step1Title")}</h3>
          <p>{t("settings.security.http.step1Body")}</p>
          <p>{t("settings.security.http.warnOn")}</p>
          <div className="dialog-actions">
            <button type="button" onClick={close}>
              {t("ui.cancel")}
            </button>
            <button type="button" className="danger" onClick={() => setStep(2)}>
              {t("settings.security.http.continue")}
            </button>
          </div>
        </Modal>
      )}
      {step === 2 && (
        <Modal labelId="http-step2" onClose={close}>
          <form onSubmit={submit}>
            <h3 id="http-step2">{t("settings.security.http.step2Title")}</h3>
            <p>{t("settings.security.http.step2Body", { word: CONFIRM_WORD })}</p>
            <label>
              {CONFIRM_WORD}
              <input value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" autoFocus />
            </label>
            {error && <p role="alert">{error}</p>}
            <div className="dialog-actions">
              <button type="button" onClick={close}>
                {t("ui.cancel")}
              </button>
              <button type="submit" className="danger" disabled={busy || typed.trim().toUpperCase() !== CONFIRM_WORD}>
                {t("settings.security.http.confirm")}
              </button>
            </div>
          </form>
        </Modal>
      )}
    </section>
  );
}
