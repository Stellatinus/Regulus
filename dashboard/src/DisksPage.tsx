import { useCallback, useEffect, useState } from "react";
import {
  can,
  fetchAllDisks,
  fetchDiskUsageRanking,
  type DiskLifecycleRecord,
  type DiskLifecycleStatus,
  type DiskReports,
  type DiskUsageRankingResponse,
} from "./api";
import { Button, Card, Input, Notice, PageHeader, Row, StatusBadge, Table, Text } from "./components";
import { DiskDetailModal } from "./disks/DiskDetailModal";
import { DiskUsageSection } from "./disks/DiskUsageSection";
import { formatDiskServer, formatMoney, statusVariant } from "./disks/diskFormat";
import { formatBytes } from "./format";
import { useT } from "./i18n";
import type { Session } from "./session";

export function DisksPage({ user }: { user: Session["user"] }) {
  const t = useT();
  const canManage = can(user, "inventory.manage");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [disks, setDisks] = useState<DiskLifecycleRecord[]>([]);
  const [reports, setReports] = useState<DiskReports | null>(null);
  const [filter, setFilter] = useState<"all" | DiskLifecycleStatus>("all");
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState<DiskLifecycleRecord | null>(null);
  const [period, setPeriod] = useState<"1h" | "24h" | "7d" | "30d">("24h");
  const [agentFilter, setAgentFilter] = useState("");
  const [ranking, setRanking] = useState<DiskUsageRankingResponse | null>(null);

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setError(null);
    try {
      const res = await fetchAllDisks(signal);
      setDisks(res.disks);
      setReports(res.reports);
    } catch (e) {
      if ((e as Error).name !== "AbortError") {
        setError((e as Error).message || "Failed to load disks");
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    const c = new AbortController();
    fetchAllDisks(c.signal)
      .then((res) => {
        setDisks(res.disks);
        setReports(res.reports);
        setError(null);
      })
      .catch((e) => {
        if ((e as Error).name !== "AbortError") {
          setError((e as Error).message || "Failed to load disks");
        }
      })
      .finally(() => setLoading(false));
    return () => c.abort();
  }, []);

  useEffect(() => {
    const c = new AbortController();
    fetchDiskUsageRanking({ period, agent: agentFilter || undefined }, c.signal)
      .then(setRanking)
      .catch(() => setRanking(null));
    return () => c.abort();
  }, [period, agentFilter]);

  const q = query.trim().toLowerCase();
  const shown = disks.filter((d) => {
    if (filter !== "all" && d.status !== filter) return false;
    if (!q) return true;
    return `${d.model} ${d.vendor} ${d.serial} ${formatDiskServer(d.agent, t)} ${d.agent} ${d.device} ${d.key}`.toLowerCase().includes(q);
  });

  return (
    <div className="page">
      <PageHeader title={t("servers.disksPage.title")} subtitle={t("servers.disksPage.subtitle")} />
      {error && <Notice kind="error">{error}</Notice>}
      {reports && (
        <Card as="section" variant="panel" mb={16}>
          <div className="cards-grid">
            <div className="stat-card">
              <div className="stat-label">{t("servers.disksPage.report.total")}</div>
              <div className="stat-value">{reports.total_disks}</div>
              <Text as="div" tone="muted" small>
                {reports.active_disks} {t("servers.disksPage.status.active").toLowerCase()} · {reports.not_seen_disks}{" "}
                {t("servers.disksPage.status.not_seen").toLowerCase()} · {reports.retired_disks + reports.failed_disks}{" "}
                {t("servers.disksPage.status.retired").toLowerCase()}
              </Text>
            </div>
            <div className="stat-card">
              <div className="stat-label">{t("servers.disksPage.report.avgLife")}</div>
              <div className="stat-value">{reports.avg_lifetime_days > 0 ? `${reports.avg_lifetime_days} d` : "-"}</div>
            </div>
            <div className="stat-card">
              <div className="stat-label">{t("servers.disksPage.report.replaceRate")}</div>
              <div className="stat-value">{reports.replacement_rate_per_year > 0 ? `${reports.replacement_rate_per_year}/yr` : "-"}</div>
            </div>
            <div className="stat-card">
              <div className="stat-label">{t("servers.disksPage.report.projectedCost")}</div>
              <div className="stat-value">
                {reports.projected_cost_next_year_cents > 0 ? formatMoney(reports.projected_cost_next_year_cents, reports.currency) : "-"}
              </div>
              {reports.total_spent_cents > 0 && (
                <Text as="div" tone="muted" small>{formatMoney(reports.total_spent_cents, reports.currency)}</Text>
              )}
            </div>
          </div>
          <Text as="p" tone="muted" small mt={8}>{t("servers.disksPage.report.estimate")}</Text>
        </Card>
      )}

      <Card as="section" variant="panel">
        <Row className="toolbar" gap={8} wrap mb={12}>
          <Input
            type="search"
            width="auto"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("servers.disksPage.search")}
            aria-label={t("servers.disksPage.search")}
          />
          {(["all", "active", "not_seen", "retired", "failed"] as const).map((st) => (
            <Button
              key={st}
              variant={filter === st ? "primary" : "default"}
              onClick={() => setFilter(st)}
            >
              {st === "all" ? t("servers.disksPage.filter.all") : t(`servers.disksPage.status.${st}`)}
            </Button>
          ))}
        </Row>

        {loading ? (
          <Text as="p" tone="muted">{t("servers.disksPage.loading")}</Text>
        ) : (
          <Table
            rows={shown}
            rowKey={(d) => d.key}
            empty={t("servers.disksPage.empty")}
            columns={[
              {
                key: "disk",
                header: t("servers.disksPage.col.disk"),
                render: (d) => (
                  <Button className="link-btn" onClick={() => setSelected(d)}>
                    <strong>{[d.vendor, d.model].filter(Boolean).join(" ") || d.device}</strong>
                    <Text as="div" tone="muted" mono small>
                      {d.device} · {d.size_bytes ? formatBytes(d.size_bytes) : "-"} · {d.serial || d.key}
                    </Text>
                  </Button>
                ),
              },
              { key: "server", header: t("servers.disksPage.col.server"), className: "mono", render: (d) => formatDiskServer(d.agent, t) },
              {
                key: "status",
                header: t("servers.disksPage.col.status"),
                render: (d) => <StatusBadge state={statusVariant(d.status)}>{t(`servers.disksPage.status.${d.status}`)}</StatusBadge>,
              },
              {
                key: "age",
                header: t("servers.disksPage.col.age"),
                render: (d) => (
                  <span>
                    {d.age_days} d{d.power_on_hours !== undefined ? ` · ${d.power_on_hours} h` : ""}
                  </span>
                ),
              },
              { key: "warranty", header: t("servers.disksPage.col.warranty"), render: (d) => d.warranty_end || "-" },
              {
                key: "price",
                header: t("servers.disksPage.col.price"),
                render: (d) => (d.price_cents ? formatMoney(d.price_cents, d.currency || "EUR") : "-"),
              },
            ]}
          />
        )}
      </Card>

      {ranking && (
        <DiskUsageSection
          ranking={ranking}
          period={period}
          agentFilter={agentFilter}
          onPeriodChange={setPeriod}
          onAgentChange={setAgentFilter}
        />
      )}

      {selected && (
        <DiskDetailModal
          disk={selected}
          canManage={canManage}
          onClose={() => setSelected(null)}
          onSaved={() => {
            setSelected(null);
            void load();
          }}
        />
      )}
    </div>
  );
}
