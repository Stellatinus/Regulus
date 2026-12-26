import type { DiskUsageRankingResponse } from "../api";
import { Button, Card, Notice, Row, Select, StatusBadge, Table, Text } from "../components";
import { formatBytes } from "../format";
import { useT } from "../i18n";
import { formatDiskServer } from "./diskFormat";

export function DiskUsageSection({
  ranking,
  period,
  agentFilter,
  onPeriodChange,
  onAgentChange,
}: {
  ranking: DiskUsageRankingResponse;
  period: "1h" | "24h" | "7d" | "30d";
  agentFilter: string;
  onPeriodChange: (p: "1h" | "24h" | "7d" | "30d") => void;
  onAgentChange: (agent: string) => void;
}) {
  const t = useT();
  const agentsList = ranking.agents ?? [];
  const noCgroup = agentsList.filter((a) => a.cgroup_io_state === "not_enabled" || a.cgroup_io_state === "unavailable").map((a) => a.agent);
  const notReported = agentsList.filter((a) => a.cgroup_io_state === "not_reported").map((a) => a.agent);

  return (
    <Card as="section" variant="panel" mt={16}>
      <Row justify="between" align="center" wrap gap={8} mb={12}>
        <div>
          <h3>{t("servers.disksPage.usage.title")}</h3>
          <Text as="p" tone="muted" small>{t("servers.disksPage.usage.subtitle")}</Text>
        </div>
        <Row gap={8} wrap align="center">
          {(["1h", "24h", "7d", "30d"] as const).map((p) => (
            <Button key={p} variant={period === p ? "primary" : "default"} onClick={() => onPeriodChange(p)}>
              {p}
            </Button>
          ))}
          <Select
            aria-label={t("servers.disksPage.usage.serverFilter")}
            value={agentFilter}
            onChange={(e) => onAgentChange(e.target.value)}
            options={[
              { value: "", label: t("servers.disksPage.usage.allServers") },
              ...agentsList.map((a) => ({ value: a.agent, label: a.agent })),
            ]}
          />
        </Row>
      </Row>

      {noCgroup.length > 0 && (
        <Notice kind="info">{t("servers.disksPage.usage.cgroupUnavailable", { servers: noCgroup.join(", ") })}</Notice>
      )}
      {notReported.length > 0 && (
        <Notice kind="info">{t("servers.disksPage.usage.notReported", { servers: notReported.join(", ") })}</Notice>
      )}

      <Text as="h4" mt={12}>{t("servers.disksPage.usage.rankingTitle")}</Text>
      {(ranking.ranking ?? []).length === 0 ? (
        <Text as="p" tone="muted">{t("servers.disksPage.usage.rankingEmpty")}</Text>
      ) : (
        <Table
          rows={ranking.ranking ?? []}
          rowKey={(r) => `${r.agent}:${r.unit}:${r.disk_key}`}
          columns={[
            { key: "unit", header: t("servers.disksPage.usage.col.service"), className: "mono", render: (r) => r.unit },
            { key: "agent", header: t("servers.disksPage.usage.col.server"), className: "mono", render: (r) => formatDiskServer(r.agent, t) },
            { key: "disk", header: t("servers.disksPage.usage.col.disk"), className: "mono", render: (r) => r.device || r.disk_key },
            { key: "written", header: t("servers.disksPage.usage.col.written"), render: (r) => formatBytes(r.write_bytes) },
            { key: "read", header: t("servers.disksPage.usage.col.read"), render: (r) => formatBytes(r.read_bytes) },
          ]}
        />
      )}

      <Text as="h4" mt={16}>{t("servers.disksPage.usage.spaceTitle")}</Text>
      <Text as="p" tone="muted" small>{t("servers.disksPage.usage.spaceNote")}</Text>
      {(ranking.services_space ?? []).length === 0 ? (
        <Text as="p" tone="muted">{t("servers.disksPage.usage.spaceEmpty")}</Text>
      ) : (
        <Table
          rows={ranking.services_space ?? []}
          rowKey={(s) => `${s.agent}:${s.unit}:${s.path}`}
          columns={[
            { key: "unit", header: t("servers.disksPage.usage.col.service"), className: "mono", render: (s) => s.unit },
            { key: "agent", header: t("servers.disksPage.usage.col.server"), className: "mono", render: (s) => formatDiskServer(s.agent, t) },
            { key: "path", header: t("servers.disksPage.usage.col.path"), className: "mono", render: (s) => s.path },
            { key: "mount", header: t("servers.disksPage.usage.col.mount"), className: "mono", render: (s) => s.mount_point ? `${s.mount_point} (${s.fs_type})` : "-" },
            { key: "size", header: t("servers.disksPage.usage.col.size"), render: (s) => (s.status === "permission_denied" || s.status === "not_found" ? "-" : formatBytes(s.bytes)) },
            {
              key: "state",
              header: t("servers.disksPage.usage.col.state"),
              render: (s) => (
                <StatusBadge state={s.status === "ok" ? "ok" : s.status === "partial" ? "warn" : "off"}>
                  {t(`servers.disksPage.usage.status.${s.status}` as Parameters<typeof t>[0])}
                </StatusBadge>
              ),
            },
          ]}
        />
      )}
    </Card>
  );
}
