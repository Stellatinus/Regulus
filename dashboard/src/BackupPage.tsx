import { useState, type FormEvent } from "react";
import { createBackup } from "./api";
import { useT } from "./i18n";
import { errorMessage } from "./useApiList";

// MIN_PASSPHRASE is the shortest passphrase the hub accepts (MinBackupPassphrase
// in internal/hub/backup_api.go).
export const MIN_PASSPHRASE = 12;

// BackupSettings is Settings → Backup (#418): the administrator chooses a
// passphrase and downloads an encrypted copy of the hub, which `regulus
// restore` opens. The proof of the password is asked by the usual step-up
// dialog. The passphrase stays in this component and is cleared once the file
// has been made; the hub does not keep it.
export function BackupSettings() {
  const t = useT();
  const [passphrase, setPassphrase] = useState("");
  const [again, setAgain] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setDone("");
    if ([...passphrase].length < MIN_PASSPHRASE) {
      setError(t("settings.backup.short", { min: MIN_PASSPHRASE }));
      return;
    }
    if (passphrase !== again) {
      setError(t("settings.backup.mismatch"));
      return;
    }
    setError("");
    setBusy(true);
    try {
      const file = await createBackup(passphrase);
      const name = file.filename || "regulus-backup.rgb";
      const url = URL.createObjectURL(file.blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = name;
      document.body.appendChild(link);
      link.click();
      link.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 10_000);
      setPassphrase("");
      setAgain("");
      setDone(t("settings.backup.done", { name }));
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="settings-card">
      <div className="settings-card-title">{t("settings.backup.title")}</div>
      <p className="settings-card-desc">{t("settings.backup.desc")}</p>
      <p className="hint" role="note">
        {t("settings.backup.warn")}
      </p>
      <form onSubmit={submit} noValidate>
        <label className="popover-field">
          <span>{t("settings.backup.passphrase")}</span>
          <input
            type="password"
            autoComplete="new-password"
            value={passphrase}
            onChange={(e) => setPassphrase(e.target.value)}
            aria-describedby="backup-hint"
          />
        </label>
        <p id="backup-hint" className="hint">
          {t("settings.backup.hint", { min: MIN_PASSPHRASE })}
        </p>
        <label className="popover-field">
          <span>{t("settings.backup.confirm")}</span>
          <input type="password" autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} />
        </label>
        <p>
          <button type="submit" className="btn primary" disabled={busy}>
            {busy ? t("settings.backup.working") : t("settings.backup.download")}
          </button>
        </p>
      </form>
      {error && <p role="alert">{error}</p>}
      {done && <p role="status">{done}</p>}
      <p className="hint">{t("settings.backup.notIncluded")}</p>
      <p className="hint">{t("settings.backup.restore")}</p>
    </div>
  );
}
