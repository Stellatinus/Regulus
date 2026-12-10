import { useCallback, useEffect, useState, type FormEvent } from "react";
import {
  ApiError,
  cancelMigration,
  checkMigration,
  fetchMigration,
  prepareSwitch,
  startMigration,
  type DatabaseType,
  type MigrationCheck,
  type MigrationRequest,
  type MigrationStatus,
} from "../api";
import { Button, Card, ConfirmButton, CopyButton, FactList, Field, Hint, Input, Notice, SettingRow, StatusBadge, Switch, type StatusState } from "../components";
import { useT, type MessageKey } from "../i18n";
import { errorMessage } from "../useApiList";

// How often the page asks for the state while a copy runs.
const POLL_MS = 1_000;

const BADGE: Record<MigrationCheck["state"], StatusState> = { ok: "ok", warn: "warn", fail: "failed", skipped: "off" };

// The PostgreSQL fields of the form; the password is kept in this component
// only, sent with check and start, and never shown again.
interface PgForm {
  host: string;
  port: string;
  name: string;
  user: string;
  password: string;
  sslmode: string;
  sslrootcert: string;
  schema: string;
}

const EMPTY_PG: PgForm = { host: "", port: "5432", name: "regulus", user: "regulus", password: "", sslmode: "prefer", sslrootcert: "", schema: "" };

// DatabaseMigration is the "Move to the other database" card of Settings →
// Database (#124, needs storage.migrate). It runs the hub's move: checks of the
// target, then a copy verified table by table while the hub is in maintenance,
// then a prepared switch that `sudo regulus db switch` makes on the hub's
// machine (the hub cannot write /etc/regulus/regulus.env nor restart itself).
// Starting and preparing need the proof of the password (the step-up dialog
// opens by itself). The same steps are in the console and in
// `regulus db migrate`.
export function DatabaseMigration() {
  const t = useT();
  const [status, setStatus] = useState<MigrationStatus | null>(null);
  const [pg, setPg] = useState<PgForm>(EMPTY_PG);
  const [moveAside, setMoveAside] = useState(false);
  const [checks, setChecks] = useState<MigrationCheck[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback((signal?: AbortSignal) => {
    fetchMigration(signal).then(setStatus, (err: unknown) => {
      if (!signal?.aborted) setError(errorMessage(err));
    });
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    load(controller.signal);
    return () => controller.abort();
  }, [load]);

  // While the copy runs, follow it.
  const running = status?.phase === "running";
  useEffect(() => {
    if (!running) return;
    const controller = new AbortController();
    const timer = setInterval(() => load(controller.signal), POLL_MS);
    return () => {
      controller.abort();
      clearInterval(timer);
    };
  }, [running, load]);

  if (!status) {
    return error ? <Notice kind="error">{error}</Notice> : null;
  }

  const target: DatabaseType = status.current_type === "sqlite" ? "postgres" : "sqlite";
  const targetName = t(target === "postgres" ? "settings.migrate.postgres" : "settings.migrate.sqlite");

  const request = (): MigrationRequest => {
    if (target === "sqlite") return { target: { type: "sqlite" }, move_aside: moveAside };
    const port = Number.parseInt(pg.port, 10);
    return {
      target: {
        type: "postgres",
        host: pg.host.trim(),
        port: Number.isFinite(port) ? port : undefined,
        name: pg.name.trim(),
        user: pg.user.trim(),
        password: pg.password,
        sslmode: pg.sslmode.trim(),
        sslrootcert: pg.sslrootcert.trim() || undefined,
        schema: pg.schema.trim() || undefined,
      },
    };
  };

  // act runs one call, shows its error, and takes the state it answers.
  const act = async (call: () => Promise<MigrationStatus | { checks: MigrationCheck[] }>) => {
    setBusy(true);
    setError(null);
    try {
      const out = await call();
      if ("phase" in out) {
        setStatus(out);
        if (out.checks) setChecks(out.checks);
      } else {
        setChecks(out.checks);
      }
    } catch (err) {
      setError(errorMessage(err));
      // A start refused by the checks: show which ones, then the state.
      if (err instanceof ApiError && err.code === "migration_checks_failed") {
        checkMigration(request()).then((out) => setChecks(out.checks), () => {});
      }
      load();
    } finally {
      setBusy(false);
    }
  };

  const check = (e?: FormEvent) => {
    e?.preventDefault();
    void act(() => checkMigration(request()));
  };

  const field = (key: keyof PgForm, label: MessageKey, opts: { type?: string; hint?: MessageKey; auto?: string } = {}) => (
    <Field label={<span>{t(label)}</span>} hint={opts.hint ? t(opts.hint) : undefined}>
      <Input
        type={opts.type ?? "text"}
        autoComplete={opts.auto ?? "off"}
        value={pg[key]}
        disabled={status.phase !== "idle" && status.phase !== "failed"}
        onChange={(e) => setPg({ ...pg, [key]: e.target.value })}
      />
    </Field>
  );

  const shownChecks = checks ?? status.checks ?? null;
  const editable = status.phase === "idle" || status.phase === "failed";
  const result = status.result;

  return (
    <Card as="section" variant="ruled" headingId="database-migrate-heading" title={t("settings.migrate.title")} description={t("settings.migrate.desc", { target: targetName })}>
      <Hint>{t("settings.migrate.safe")}</Hint>

      {editable && (
        <form onSubmit={check} noValidate aria-labelledby="database-migrate-heading">
          {target === "postgres" ? (
            <>
              {field("host", "settings.migrate.host")}
              {field("port", "settings.migrate.port", { type: "number" })}
              {field("name", "settings.migrate.name")}
              {field("user", "settings.migrate.user")}
              {field("password", "settings.migrate.password", { type: "password", hint: "settings.migrate.passwordHint", auto: "new-password" })}
              {field("sslmode", "settings.migrate.sslmode")}
              {field("sslrootcert", "settings.migrate.sslrootcert")}
              {field("schema", "settings.migrate.schema", { hint: "settings.migrate.schemaHint" })}
            </>
          ) : (
            <SettingRow id="migrate-move-aside" label={t("settings.migrate.moveAside")}>
              <Switch id="migrate-move-aside" checked={moveAside} onChange={setMoveAside} />
            </SettingRow>
          )}
          <p>
            <Button variant="action" type="submit" busy={busy} disabled={busy}>
              {busy ? t("settings.migrate.checking") : t("settings.migrate.check")}
            </Button>{" "}
            <ConfirmButton
              label={t("settings.migrate.start")}
              message={t("settings.migrate.startConfirm")}
              confirmLabel={t("settings.migrate.start")}
              disabled={busy}
              onConfirm={() => void act(() => startMigration(request()))}
            />
          </p>
        </form>
      )}

      {shownChecks && shownChecks.length > 0 && (
        <FactList
          items={shownChecks.map((c) => ({
            key: c.id,
            name: t(`settings.migrate.check.${c.id}`),
            value: (
              <>
                <StatusBadge state={BADGE[c.state]}>{t(`settings.migrate.state.${c.state}`)}</StatusBadge> {c.detail}
              </>
            ),
          }))}
        />
      )}

      {status.actor && status.phase !== "idle" && <Hint>{t("settings.migrate.byOther", { actor: status.actor })}</Hint>}

      {status.phase === "running" && (
        <Notice kind="info">
          {status.progress
            ? t("settings.migrate.running", {
                index: status.progress.index,
                tables: status.progress.tables,
                table: status.progress.table,
                rows: status.progress.rows,
              })
            : t("settings.migrate.runningStart")}
        </Notice>
      )}

      {status.phase === "failed" && (
        <Notice kind="error">
          {t("settings.migrate.failed")} {status.error}
        </Notice>
      )}

      {(status.phase === "verified" || status.phase === "switch_prepared") && result && (
        <>
          <Notice kind="success" box>
            {t("settings.migrate.verified", { rows: result.rows, tables: result.tables.length, seconds: result.seconds.toFixed(1) })}
          </Notice>
          {result.moved_aside && <Hint>{t("settings.migrate.movedAside", { path: result.moved_aside })}</Hint>}
          <details>
            <summary>
              {t("settings.migrate.table")} · {t("settings.migrate.rows")} · {t("settings.migrate.checksum")}
            </summary>
            <FactList mono items={result.tables.map((tb) => ({ key: tb.name, name: tb.name, value: `${tb.rows} · ${tb.checksum}` }))} />
          </details>
        </>
      )}

      {status.phase === "verified" && (
        <p>
          <ConfirmButton
            danger={false}
            label={t("settings.migrate.prepare")}
            message={t("settings.migrate.prepareConfirm", { target: targetName })}
            confirmLabel={t("settings.migrate.prepare")}
            disabled={busy}
            onConfirm={() => void act(prepareSwitch)}
          />
        </p>
      )}

      {status.phase === "switch_prepared" && status.switch_command && (
        <>
          <Notice kind="info" box>
            {t("settings.migrate.prepared")}
          </Notice>
          <p>
            <code>{status.switch_command}</code>{" "}
            <CopyButton text={status.switch_command} label={t("settings.migrate.copy")} copiedLabel={t("settings.migrate.copied")} />
          </p>
        </>
      )}

      {(status.phase === "running" || status.phase === "verified" || status.phase === "switch_prepared") && (
        <p>
          <ConfirmButton label={t("settings.migrate.cancel")} message={t("settings.migrate.cancelConfirm")} confirmLabel={t("settings.migrate.cancel")} disabled={busy} onConfirm={() => void act(cancelMigration)} />
        </p>
      )}

      {error && <Notice kind="error">{error}</Notice>}
    </Card>
  );
}
