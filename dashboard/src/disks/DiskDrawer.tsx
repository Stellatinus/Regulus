import { useState } from "react";
import { requestDiskSmartScan, type DiskLifecycleRecord } from "../api";
import { Button, Card, Drawer, FactList, Notice, Row, StatusBadge, Text } from "../components";
import { formatBytes } from "../format";
import { useT } from "../i18n";
import { formatDiskServer, statusVariant } from "./diskFormat";

export function DiskDrawer({
  disk,
  canManage,
  onClose,
  onOpenModal,
}: {
  disk: DiskLifecycleRecord | null;
  canManage: boolean;
  onClose: () => void;
  onOpenModal: () => void;
}) {
  const t = useT();
  const [scanning, setScanning] = useState(false);
  const [scanMsg, setScanMsg] = useState<string | null>(null);
  const [scanErr, setScanErr] = useState<string | null>(null);

  if (!disk) return null;
  const name = [disk.vendor, disk.model].filter(Boolean).join(" ") || disk.device;
  const subtitle = [disk.transport?.toUpperCase(), formatDiskServer(disk.agent, t), disk.size_bytes ? formatBytes(disk.size_bytes) : undefined].filter(Boolean).join(" · ");

  const runScan = async () => {
    setScanning(true);
    setScanMsg(null);
    setScanErr(null);
    try {
      const res = await requestDiskSmartScan(disk.key);
      setScanMsg(t("servers.disksPage.drawer.scanQueued", { agent: formatDiskServer(res.agent, t) }));
    } catch (e) {
      setScanErr((e as Error).message || "Failed to schedule S.M.A.R.T. analysis");
    } finally {
      setScanning(false);
    }
  };

  return (
    <Drawer
      open
      side="left"
      onClose={onClose}
      title={name}
      subtitle={subtitle}
      badge={<StatusBadge variant="pill" state={statusVariant(disk.status)}>{t(`servers.disksPage.status.${disk.status}`)}</StatusBadge>}
      closeLabel={t("servers.disksPage.close")}
    >
      <Card variant="panel" title={t("servers.disksPage.drawer.identity")}>
        <FactList
          items={[
            { name: t("servers.disksPage.drawer.serial"), value: <Text mono>{disk.serial || "-"}</Text> },
            { name: t("servers.disksPage.drawer.firstSeen"), value: <Text mono>{disk.first_seen ? disk.first_seen.slice(0, 10) : "-"}</Text> },
            { name: t("servers.disksPage.col.warranty"), value: disk.warranty_end || "-" },
          ]}
        />
      </Card>

      <Card variant="panel" title={t("servers.disksPage.drawer.smart")}>
        <FactList
          items={[
            { name: t("servers.disksPage.col.status"), value: disk.smart_verdict || disk.smart_status || t("servers.disksPage.status.not_seen") },
            ...(disk.smart_temp_c !== undefined ? [{ name: "Temp", value: <Text mono>{`${disk.smart_temp_c}°C`}</Text> }] : []),
            ...(disk.power_on_hours !== undefined ? [{ name: t("servers.disksPage.col.age"), value: <Text mono>{`${disk.age_days} d · ${disk.power_on_hours} h`}</Text> }] : []),
          ]}
        />
        {disk.smart_message && <Text as="p" tone="muted" small mt={8}>{disk.smart_message}</Text>}
        {scanMsg && <Notice kind="success" mt={8}>{scanMsg}</Notice>}
        {scanErr && <Notice kind="error" mt={8}>{scanErr}</Notice>}
        <Row gap={8} mt={12} wrap>
          <Button variant="primary" onClick={onOpenModal}>{t("servers.disksPage.drawer.allParams")}</Button>
          {canManage && (
            <Button variant="default" busy={scanning} onClick={() => void runScan()}>
              {t("servers.disksPage.drawer.runScan")}
            </Button>
          )}
        </Row>
      </Card>

      <Card variant="panel" title={t("servers.disksPage.drawer.partitions")}>
        {!disk.partitions || disk.partitions.length === 0 ? (
          <Text as="p" tone="muted" small>{t("servers.disksPage.drawer.partitionsEmpty")}</Text>
        ) : (
          <FactList
            items={disk.partitions.map((p) => ({
              name: [p.label, p.mount_point, p.fs_type].filter(Boolean).join(" · "),
              value: <Text mono>{formatBytes(p.used_bytes)}</Text>,
            }))}
          />
        )}
      </Card>
    </Drawer>
  );
}
