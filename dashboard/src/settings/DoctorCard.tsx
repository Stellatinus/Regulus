import { useState } from "react";
import { fetchDoctor, type DoctorReport } from "../api";
import { Button, Card, Notice, StatusList, Text } from "../components";
import { useT } from "../i18n";

export function DoctorCard() {
  const t = useT();
  const [report, setReport] = useState<DoctorReport | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const run = async () => {
    setBusy(true);
    setError(null);
    try {
      setReport(await fetchDoctor());
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card
      as="section"
      variant="ruled"
      mt={16}
      headingId="doctor-heading"
      title={t("core.doctor.title")}
      description={t("core.doctor.desc")}
      actions={
        <Button variant="action" busy={busy} onClick={() => void run()}>
          {busy ? t("core.doctor.running") : t("core.doctor.run")}
        </Button>
      }
    >
      {error && <Notice kind="error">{error}</Notice>}
      {!report && !error && <Text tone="muted">{t("core.doctor.empty")}</Text>}
      {report && (
        <StatusList
          items={report.checks.map((c) => ({
            key: c.id,
            tone: c.status === "pass" ? "ok" : c.status === "warn" ? "warn" : "crit",
            word: c.status.toUpperCase(),
            children: `${c.id}: ${c.summary}`,
            details: [c.detail, c.remediation ? `fix: ${c.remediation}` : undefined].filter(
              (v): v is string => Boolean(v),
            ),
          }))}
        />
      )}
    </Card>
  );
}
