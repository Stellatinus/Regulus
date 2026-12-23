import { useCallback, useEffect, useState, type FormEvent } from "react";
import {
  createBackup,
  downloadKeptBackup,
  getBackupStatus,
  restoreKeptBackup,
  restoreUploadedBackup,
  runBackupNow,
  setBackupSchedule,
  type BackupStatus,
  type DownloadedFile,
  type KeptBackup,
} from "./api";
import { useT } from "./i18n";
import { useCan } from "./session";
import { errorMessage } from "./useApiList";
import { formatBytes } from "./format";
import { Button, Card, DetailsDialog, Field, Hint, Input, Notice, SettingRow, Switch, Table, Row } from "./components";

// Over 300 lines on purpose: the download, the kept backups and the restore dialog are one
// flow over the same file and passphrase rules.

// MIN_PASSPHRASE is the shortest passphrase the hub accepts (MinBackupPassphrase
// in internal/hub/backup_api.go).
export const MIN_PASSPHRASE = 12;

// saveFile hands a file the hub made to the browser, and returns its name.
function saveFile(file: DownloadedFile, fallback: string): string {
  const name = file.filename || fallback;
  const url = URL.createObjectURL(file.blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = name;
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 10_000);
  return name;
}

// BackupSettings is Settings → Backup: the download (#418), then the hub's
// own backups and the restore (#651, KeptBackups below).
export function BackupSettings() {
  return (
    <>
      <BackupDownload />
      <KeptBackups />
    </>
  );
}

// BackupDownload is the download of #418: the administrator chooses a
// passphrase and downloads an encrypted copy of the hub, which `regulus
// restore` opens. The proof of the password is asked by the usual step-up
// dialog. The passphrase stays in this component and is cleared once the file
// has been made; the hub does not keep it.
function BackupDownload() {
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
      const name = saveFile(file, "regulus-backup.rgb");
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
    <Card title={t("settings.backup.title")} description={t("settings.backup.desc")}>
      <Hint role="note">
        {t("settings.backup.warn")}
      </Hint>
      <form onSubmit={submit} noValidate>
        <Field id="backup" label={t("settings.backup.passphrase")} hint={t("settings.backup.hint", { min: MIN_PASSPHRASE })}>
          <Input type="password" autoComplete="new-password" value={passphrase} onChange={(e) => setPassphrase(e.target.value)} />
        </Field>
        <Field label={t("settings.backup.confirm")}>
          <Input type="password" autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} />
        </Field>
        <p>
          <Button variant="primary" type="submit" disabled={busy}>
            {busy ? t("settings.backup.working") : t("settings.backup.download")}
          </Button>
        </p>
      </form>
      {error && <Notice kind="error">{error}</Notice>}
      {done && <Notice kind="success">{done}</Notice>}
      <Hint>{t("settings.backup.notIncluded")}</Hint>
      <Hint>{t("settings.backup.restore")}</Hint>
    </Card>
  );
}

// KeptBackups is the second half of Settings → Backup (#651): the schedule of
// the hub's own backups with its stored passphrase, the files the hub keeps in
// data_dir/backups (scheduled and pre-update) with Download and Restore, and
// the result of the last restore.
function KeptBackups() {
  const t = useT();
  const mayRestore = useCan("backup.restore");
  const [status, setStatus] = useState<BackupStatus | null>(null);
  const [loadError, setLoadError] = useState("");
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  const [busy, setBusy] = useState(false);
  const [enabled, setEnabled] = useState(false);
  const [time, setTime] = useState("03:30");
  const [keep, setKeep] = useState(7);
  const [passphrase, setPassphrase] = useState("");
  const [again, setAgain] = useState("");
  const [restoring, setRestoring] = useState<KeptBackup | "upload" | null>(null);

  const apply = useCallback((st: BackupStatus) => {
    setStatus(st);
    setEnabled(st.schedule.enabled);
    setTime(st.schedule.time);
    setKeep(st.schedule.keep);
  }, []);
  // Reads the status again after a change.
  const load = useCallback(async () => {
    try {
      apply(await getBackupStatus());
    } catch (err) {
      setError(errorMessage(err));
    }
  }, [apply]);
  useEffect(() => {
    const c = new AbortController();
    getBackupStatus(c.signal).then(apply, (err: unknown) => {
      if (!c.signal.aborted) setLoadError(errorMessage(err));
    });
    return () => c.abort();
  }, [apply]);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setDone("");
    if (passphrase !== "" && [...passphrase].length < MIN_PASSPHRASE) {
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
      const st = await setBackupSchedule({ enabled, time, keep }, passphrase === "" ? undefined : passphrase);
      setStatus(st);
      setPassphrase("");
      setAgain("");
      setDone(t("settings.backupKept.saved"));
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const runNow = async () => {
    setDone("");
    setError("");
    setBusy(true);
    try {
      const f = await runBackupNow();
      setDone(t("settings.backupKept.madeNow", { name: f.name }));
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const download = async (f: KeptBackup) => {
    setError("");
    try {
      saveFile(await downloadKeptBackup(f.name), f.name);
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  if (loadError) return <Notice kind="error">{loadError}</Notice>;
  if (!status) return <p>{t("settings.backupKept.loading")}</p>;
  const last = status.last;
  const result = status.restore;
  return (
    <>
      <Card as="form" onSubmit={save} variant="ruled" stack headingId="backup-schedule" title={t("settings.backupKept.scheduleTitle")}>
        <Hint role="note">
          {t("settings.backupKept.protects")}
        </Hint>
        {status.postgres && !status.passphrase_set && <Notice kind="warn">{t("settings.backupKept.postgresNoPassphrase")}</Notice>}
        {!status.postgres && status.updates_enabled === true && !status.passphrase_set && <Notice kind="warn">{t("settings.backupKept.updatesNoPassphrase")}</Notice>}
        <SettingRow id="backup-enabled" label={t("settings.backupKept.enabled")} hint={t("settings.backupKept.enabledHint")}>
          <Switch id="backup-enabled" checked={enabled} onChange={setEnabled} />
        </SettingRow>
        <Field label={t("settings.backupKept.time")} hint={t("settings.backupKept.timeHint")}>
          <Input type="time" value={time} onChange={(e) => setTime(e.target.value)} required />
        </Field>
        <Field label={t("settings.backupKept.keep")} hint={t("settings.backupKept.keepHint")}>
          <Input type="number" min={1} max={90} value={keep} onChange={(e) => setKeep(Number(e.target.value))} />
        </Field>
        <Field
          label={status.passphrase_set ? t("settings.backupKept.newPassphrase") : t("settings.backupKept.passphrase")}
          hint={status.passphrase_set ? t("settings.backupKept.passphraseSet") : t("settings.backup.hint", { min: MIN_PASSPHRASE })}
        >
          <Input type="password" autoComplete="new-password" value={passphrase} onChange={(e) => setPassphrase(e.target.value)} />
        </Field>
        <Field label={t("settings.backupKept.confirm")}>
          <Input type="password" autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} />
        </Field>
        <Row actions as="p">
          <Button variant="primary" type="submit" disabled={busy}>
            {t("settings.backupKept.save")}
          </Button>
          <Button disabled={busy || !status.passphrase_set} onClick={() => void runNow()}>
            {t("settings.backupKept.runNow")}
          </Button>
        </Row>
        {error && <Notice kind="error">{error}</Notice>}
        {done && <Notice kind="success">{done}</Notice>}
        <Hint>
          {last
            ? last.ok
              ? t("settings.backupKept.lastOk", { when: new Date(last.at).toLocaleString(), name: last.file ?? "" })
              : t("settings.backupKept.lastFailed", { when: new Date(last.at).toLocaleString() })
            : t("settings.backupKept.never")}
          {status.next ? " " + t("settings.backupKept.next", { when: new Date(status.next).toLocaleString() }) : ""}
        </Hint>
      </Card>

      <Card variant="ruled" headingId="backup-files" title={t("settings.backupKept.filesTitle")}>
        {result && (
          <Notice kind={result.outcome === "restored" ? "success" : "error"} box>
            {result.outcome === "restored"
              ? t("settings.backupKept.restored", {
                  name: result.file,
                  made: new Date(result.backup_created_at).toLocaleString(),
                  previous: [result.previous_data, result.previous_schema].filter(Boolean).join(", "),
                })
              : t("settings.backupKept.restoreFailed", { name: result.file, reason: reasonText(t, result.reason) })}
          </Notice>
        )}
        {status.files.length === 0 ? (
          <p>{t("settings.backupKept.noFiles")}</p>
        ) : (
          <Table
            rows={status.files}
            rowKey={(f) => f.name}
            columns={[
              { key: "made", header: t("settings.backupKept.made"), title: (f) => f.name, render: (f) => new Date(f.created_at).toLocaleString() },
              {
                key: "kind",
                header: t("settings.backupKept.kind"),
                render: (f) => t(f.kind === "pre-update" ? "settings.backupKept.kindPreUpdate" : "settings.backupKept.kindScheduled"),
              },
              { key: "size", header: t("settings.backupKept.size"), render: (f) => formatBytes(f.size) },
            ]}
            actions={{
              header: t("settings.backupKept.actions"),
              name: (f) => f.name,
              render: (f) => (
                <>
                  <Button onClick={() => void download(f)} aria-label={t("settings.backupKept.downloadNamed", { name: f.name })}>
                    {t("settings.backupKept.download")}
                  </Button>
                  {mayRestore && (
                    <Button
                      variant="danger"
                      disabled={status.restore_pending}
                      onClick={() => setRestoring(f)}
                      aria-label={t("settings.backupKept.restoreNamed", { name: f.name })}
                    >
                      {t("settings.backupKept.restore")}
                    </Button>
                  )}
                </>
              ),
            }}
          />
        )}
        <Hint>{t("settings.backupKept.copyOff")}</Hint>
        {mayRestore && (
          <Row actions as="p">
            <Button disabled={status.restore_pending} onClick={() => setRestoring("upload")}>
              {t("settings.backupKept.restoreFromFile")}
            </Button>
          </Row>
        )}
      </Card>
      {restoring && <RestoreDialog file={restoring === "upload" ? null : restoring} onClose={() => setRestoring(null)} />}
    </>
  );
}

const REASONS = ["interrupted", "import_failed", "swap_failed", "database_busy", "request_unreadable", "undo_failed"] as const;

function reasonText(t: ReturnType<typeof useT>, reason?: string): string {
  const r = REASONS.find((x) => x === reason) ?? "swap_failed";
  return t(`settings.backupKept.reason.${r}`);
}

// waitForHub waits until the hub went away and answers again (or a minute
// passed), then reloads the page: every session ended with the restore, so the
// reload shows the sign-in page.
async function waitForHub(): Promise<void> {
  const started = Date.now();
  let wentAway = false;
  while (Date.now() - started < 120_000) {
    await new Promise((r) => window.setTimeout(r, 2000));
    try {
      const res = await fetch("/healthz", { cache: "no-store" });
      if (!res.ok) wentAway = true;
      else if (wentAway || Date.now() - started > 60_000) break;
    } catch {
      wentAway = true;
    }
  }
  window.location.reload();
}

// RestoreDialog is the confirmation of a restore (#651, #937): what is lost,
// an optional uploaded .rgb file when file is null, the passphrase when the
// stored one does not open the file, and a word to type. Once the hub accepted,
// it says that the hub is restarting and waits for it.
export function RestoreDialog({ file, onClose, wait = waitForHub }: { file: KeptBackup | null; onClose: () => void; wait?: () => Promise<void> }) {
  const t = useT();
  const [uploadedFile, setUploadedFile] = useState<File | null>(null);
  const [passphrase, setPassphrase] = useState("");
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [restarting, setRestarting] = useState(false);
  const word = t("settings.backupKept.confirmWord");
  const made = file ? new Date(file.created_at).toLocaleString() : "";

  const restore = async () => {
    if (!file && !uploadedFile) return;
    setError("");
    setBusy(true);
    try {
      if (file) {
        await restoreKeptBackup(file.name, passphrase);
      } else if (uploadedFile) {
        await restoreUploadedBackup(uploadedFile, passphrase);
      }
      setRestarting(true);
      void wait();
    } catch (err) {
      setError(errorMessage(err));
      setBusy(false);
    }
  };

  return (
    <DetailsDialog
      title={t("settings.backupKept.restoreTitle")}
      onClose={restarting ? () => undefined : onClose}
      footer={
        restarting ? undefined : (
          <Row actions as="p">
            <Button
              variant="danger"
              disabled={busy || (!file && !uploadedFile) || typed.trim().toLowerCase() !== word.toLowerCase()}
              onClick={() => void restore()}
            >
              {t("settings.backupKept.restoreConfirm")}
            </Button>
            <Button onClick={onClose}>{t("settings.backupKept.cancel")}</Button>
          </Row>
        )
      }
    >
      {restarting ? (
        <Notice kind="info" box>
          {t("settings.backupKept.restarting")}
        </Notice>
      ) : (
        <>
          <p>{file ? t("settings.backupKept.restoreIntro", { made }) : t("settings.backupKept.restoreUploadIntro")}</p>
          <ul>
            <li>{file ? t("settings.backupKept.loseAfter", { made }) : t("settings.backupKept.loseAfterUpload")}</li>
            <li>{t("settings.backupKept.loseEnrolled")}</li>
            <li>{t("settings.backupKept.loseSessions")}</li>
            <li>{t("settings.backupKept.keptPrevious")}</li>
          </ul>
          {!file && (
            <Field label={t("settings.backupKept.restoreFileLabel")} hint={t("settings.backupKept.restoreFileHint")}>
              <Input
                type="file"
                accept=".rgb"
                onChange={(e) => setUploadedFile(e.currentTarget.files?.[0] ?? null)}
              />
            </Field>
          )}
          <Field label={t("settings.backupKept.restorePassphrase")} hint={t("settings.backupKept.restorePassphraseHint")}>
            <Input type="password" autoComplete="off" value={passphrase} onChange={(e) => setPassphrase(e.target.value)} />
          </Field>
          <Field label={t("settings.backupKept.typeToConfirm", { word })}>
            <Input type="text" value={typed} onChange={(e) => setTyped(e.target.value)} />
          </Field>
          {error && <Notice kind="error">{error}</Notice>}
        </>
      )}
    </DetailsDialog>
  );
}
