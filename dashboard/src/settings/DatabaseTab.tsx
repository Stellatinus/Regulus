import { useState } from "react";
import { fetchDatabaseStatus } from "../api";
import { Button, Card, Notice } from "../components";
import { useT } from "../i18n";
import { useCan } from "../session";
import { ConfigTab } from "./ConfigTab";
import { DatabaseMigration } from "./DatabaseMigration";

type Result = { kind: "ok" | "down" | "unreachable"; at: Date };

// DatabaseTab is "Database" of Settings: what the hub reads from its
// configuration (ConfigTab) and a Check now button that asks the hub whether
// its database answers (GET /api/database, which needs no login). That says the
// database answered at the hub's last check, which runs every 15 seconds: it
// is not a probe of its own and does not validate the configuration (that is
// `regulus db check`, #884). The reason it does not answer stays in the hub's
// log, regulus status and the console, as for the banner (DatabaseBanner).
// Who holds storage.migrate also sees the move to the other database (#124).
export function DatabaseTab() {
  const t = useT();
  const canMigrate = useCan("storage.migrate");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<Result | null>(null);

  const check = async () => {
    setBusy(true);
    try {
      const { ok } = await fetchDatabaseStatus();
      setResult({ kind: ok ? "ok" : "down", at: new Date() });
    } catch {
      // The request failed: nothing is known about the database.
      setResult({ kind: "unreachable", at: new Date() });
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
        {result?.kind === "ok" && (
          <Notice kind="success" box>
            {t("settings.database.check.ok")}
          </Notice>
        )}
        {result?.kind === "down" && <Notice kind="error">{t("settings.database.check.down")}</Notice>}
        {result?.kind === "unreachable" && <Notice kind="error">{t("settings.database.check.unreachable")}</Notice>}
        {result && !busy && (
          <p className="muted" role="status">
            {t("settings.check.at", { time: result.at.toLocaleTimeString() })}
          </p>
        )}
      </Card>
      {canMigrate && <DatabaseMigration />}
    </>
  );
}
