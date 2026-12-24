import { useState } from "react";
import { ApiError, checkDatabase, type DatabaseCheck, type DatabaseCheckLine } from "../api";
import { Button, Card, FactList, Notice, StatusBadge, Text } from "../components";
import { useT, type MessageKey } from "../i18n";
import { useCan, useSession } from "../session";
import { errorMessage } from "../useApiList";
import { ConfigTab } from "./ConfigTab";
import { DatabaseMigration } from "./DatabaseMigration";
import { formatTime } from "../time";

type Translate = ReturnType<typeof useT>;

type Result = { kind: "done"; check: DatabaseCheck; at: Date } | { kind: "error"; message: string; at: Date };

// DatabaseTab is "Database" of Settings: what the hub reads from its
// configuration (ConfigTab) and a Check now button that runs the checks of
// `regulus db check` on the hub, now (POST /api/database/check, #884), and lists
// each: the engine, whether the database answers, whether its version is
// supported, the privileges, the migrations level and the TLS mode. The hub
// sends a code for what is wrong, never the database's own text, the address
// or the password, and this page has a text for each code.
export function DatabaseTab() {
  const t = useT();
  const session = useSession();
  const canMigrate = useCan("storage.migrate");
  const expired = session?.expired;
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<Result | null>(null);

  const check = async () => {
    setBusy(true);
    try {
      setResult({ kind: "done", check: await checkDatabase(), at: new Date() });
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) expired?.();
      else setResult({ kind: "error", message: errorMessage(err), at: new Date() });
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <ConfigTab title="settings.database.title" desc="settings.database.desc" keys={[["database.*", "settings.key.database"]]} />
      <Card
        as="section"
        variant="ruled"
        headingId="database-check-heading"
        title={t("settings.database.check.title")}
        description={t("settings.database.check.desc")}
        actions={
          <Button variant="action" busy={busy} onClick={() => void check()}>
            {busy ? t("settings.check.checking") : t("settings.check.now")}
          </Button>
        }
      >
        {result?.kind === "done" && (
          <>
            {result.check.ok ? (
              <Notice kind="success" box>
                {t("settings.database.check.allOk")}
              </Notice>
            ) : (
              <Notice kind="error">{t("settings.database.check.someFailed")}</Notice>
            )}
            <div role="group" aria-label={t("settings.database.check.list")}>
              <FactList
                prose
                items={result.check.checks.map((c) => ({
                  key: c.id,
                  name: t(`settings.database.check.id.${c.id}` as MessageKey),
                  value: <CheckValue line={c} engine={result.check.engine} t={t} />,
                }))}
              />
            </div>
          </>
        )}
        {result?.kind === "error" && <Notice kind="error">{result.message}</Notice>}
        {result && !busy && (
          <Text as="p" tone="muted" role="status">
            {t("settings.check.at", { time: formatTime(result.at) })}
          </Text>
        )}
      </Card>
      {canMigrate && <DatabaseMigration />}
    </>
  );
}

const BADGE = { ok: "ok", failed: "failed", skipped: "off", not_applicable: "off" } as const;

// CheckValue is the result of one check: its state, and a line that says what
// was found or what is wrong, from the code and the numbers the hub sent.
function CheckValue({ line, engine, t }: { line: DatabaseCheckLine; engine: DatabaseCheck["engine"]; t: Translate }) {
  return (
    <>
      <StatusBadge state={BADGE[line.status]}>{t(`settings.database.check.status.${line.status}` as MessageKey)}</StatusBadge> {checkText(line, engine, t)}
    </>
  );
}

function checkText(line: DatabaseCheckLine, engine: DatabaseCheck["engine"], t: Translate): string {
  const args = line.args ?? {};
  if (line.status === "failed") {
    const key = `settings.database.check.code.${line.code ?? "failed"}` as MessageKey;
    return t(key, args);
  }
  if (line.status === "skipped") {
    return line.id === "migrations" && args.known ? t("settings.database.check.text.noFile") : "";
  }
  switch (line.id) {
    case "engine":
      return line.value ?? "";
    case "reachable":
      return t(engine === "sqlite" ? "settings.database.check.text.reachableSqlite" : "settings.database.check.text.reachable");
    case "version":
      return args.min ? t("settings.database.check.text.versionMin", { value: line.value ?? "", min: args.min }) : t("settings.database.check.text.version", { value: line.value ?? "" });
    case "privileges":
      return line.status === "ok" ? t("settings.database.check.text.privileges") : t("settings.database.check.text.sqlite");
    case "migrations":
      return args.applied === "0" ? t("settings.database.check.text.migrationsEmpty", args) : t("settings.database.check.text.migrations", args);
    case "tls":
      if (line.status === "not_applicable") return t("settings.database.check.text.sqlite");
      if (args.encrypted === "true") return t("settings.database.check.text.tlsEncrypted", { value: line.value ?? "" });
      if (args.encrypted === "false") return t("settings.database.check.text.tlsPlain", { value: line.value ?? "" });
      return t("settings.database.check.text.tls", { value: line.value ?? "" });
  }
}
