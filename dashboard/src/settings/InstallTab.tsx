import { useState } from "react";
import { HostCheck, needsInstaller, useUpdateStatus } from "../updates";
import { fetchUpdates, repairHost } from "../api";
import { Button, Card, Notice, Text } from "../components";
import { useT } from "../i18n";
import { formatTime } from "../time";
import { DoctorCard } from "./DoctorCard";

// InstallTab is "Installation check" of Settings, in Regulus system: what this
// version needs on the machine (units, directories, settings) and the machine
// lacks, with a Repair button for what the hub can create. An update replaces
// only the executable, so this is where a missing piece shows up (#254, #787).
export function InstallTab() {
  const t = useT();
  const { status, error, busy, run } = useUpdateStatus();
  const [checkedAt, setCheckedAt] = useState<Date | null>(null);
  const hasFindings = status !== null && (status.host || status.host_repair);
  return (
    <>
      <Card as="section" variant="ruled" headingId="install-heading" title={t("settings.install.title")} description={t("settings.install.desc")}
        actions={
          <Button
            variant="action"
            busy={busy}
            onClick={() =>
              void run(async () => {
                const next = await fetchUpdates();
                setCheckedAt(new Date());
                return next;
              })
            }
          >
            {busy ? t("settings.check.checking") : t("settings.check.now")}
          </Button>
        }
      >
        {error && <Notice kind="error">{error}</Notice>}
        {checkedAt && !busy && !error && (
          <Text as="p" tone="muted" role="status">
            {t("settings.check.at", { time: formatTime(checkedAt) })}
          </Text>
        )}
        {status === null && !error && <Notice kind="info">{t("updates.loading")}</Notice>}
        {status !== null && !hasFindings && (
          <Notice kind="success" box>
            {t("settings.install.ok")}
          </Notice>
        )}
        {status !== null && hasFindings && (
          <HostCheck status={status} busy={busy} needsInstaller={needsInstaller(status)} onRepair={(items) => run(() => repairHost(items))} />
        )}
      </Card>
      <DoctorCard />
    </>
  );
}
