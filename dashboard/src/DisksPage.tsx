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
import { Button, Card, CardGrid, EmptyState, Input, Notice, PageHeader, Row, SegmentedTabs, StatusBadge, Text } from "./components";
import { DiskDetailModal } from "./disks/DiskDetailModal";
import { DiskDrawer } from "./disks/DiskDrawer";
import { DiskUsageSection } from "./disks/DiskUsageSection";
import { formatDiskServer, formatMoney, statusVariant } from "./disks/diskFormat";
import { formatBytes } from "./format";
import { useT } from "./i18n";
import type { Session } from "./session";

type DiskTab = "active" | "retired" | "alerts";

export function DisksPage({ user }: { user: Session["user"] }) {
  const t = useT();
  const canManage = can(user, "inventory.manage");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [disks, setDisks] = useState<DiskLifecycleRecord[]>([]);
  const [reports, setReports] = useState<DiskReports | null>(null);
  const [tab, setTab] = useState<DiskTab>("active");
  const [filter, setFilter] = useState<"all" | DiskLifecycleStatus>("all");
  const [query, setQuery] = useState("");
  const [drawerDisk, setDrawerDisk] = useState<DiskLifecycleRecord | null>(null);
  const [modalDisk, setModalDisk] = useState<DiskLifecycleRecord | null>(null);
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
    if (tab === "active" && (d.status === "retired" || d.status === "failed")) return false;
    if (tab === "retired" && d.status !== "retired" && d.status !== "failed") return false;
    if (tab === "alerts" && d.status !== "failed" && d.smart_verdict !== "failed" && d.smart_verdict !== "warn") return false;
    if (filter !== "all" && d.status !== filter) return false;
    if (!q) return true;
    return `${d.model} ${d.vendor} ${d.serial} ${formatDiskServer(d.agent, t)} ${d.agent} ${d.device} ${d.key}`.toLowerCase().includes(q);
  });

  return (
    <div className="page">
      <PageHeader
        title={t("servers.disksPage.title")}
        subtitle={t("servers.disksPage.subtitle")}
        actions={
          <SegmentedTabs
            kind="buttons"
            compact
            label={t("servers.disksPage.title")}
            value={tab}
            onChange={(v) => {
              setTab(v as DiskTab);
              setFilter("all");
            }}
            items={[
              { id: "active", label: t("servers.disksPage.tab.active") },
              { id: "retired", label: t("servers.disksPage.tab.retired") },
              { id: "alerts", label: t("servers.disksPage.tab.alerts") },
            ]}
          />
        }
      />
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

      <Row className="toolbar" gap={8} wrap mb={16}>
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
      ) : shown.length === 0 ? (
        <EmptyState>{t("servers.disksPage.empty")}</EmptyState>
      ) : (
        <CardGrid>
          {shown.map((d) => {
            const diskName = [d.vendor, d.model].filter(Boolean).join(" ") || d.device;
            const meta = [formatDiskServer(d.agent, t), d.size_bytes ? formatBytes(d.size_bytes) : undefined, d.smart_temp_c !== undefined ? `${d.smart_temp_c}°C` : undefined].filter(Boolean).join(" · ");
            return (
              <Card
                key={d.key}
                variant="panel"
                interactive
                title={diskName}
                actions={
                  <Row gap={6} align="center">
                    {d.transport && <StatusBadge variant="tag">{d.transport.toUpperCase()}</StatusBadge>}
                    <StatusBadge variant="pill" state={statusVariant(d.status)}>{t(`servers.disksPage.status.${d.status}`)}</StatusBadge>
                  </Row>
                }
              >
                <Text as="div" tone="muted" mono small>{meta || d.key}</Text>
                <Row justify="between" align="center" mt={12}>
                  <Text tone="muted" mono small>
                    {d.age_days} d{d.power_on_hours !== undefined ? ` · ${d.power_on_hours} h` : ""}
                  </Text>
                  <Button variant="action" size="short" onClick={() => setDrawerDisk(d)}>
                    {t("servers.disksPage.drawer.smart")}
                  </Button>
                </Row>
              </Card>
            );
          })}
        </CardGrid>
      )}

      {ranking && (
        <DiskUsageSection
          ranking={ranking}
          period={period}
          agentFilter={agentFilter}
          onPeriodChange={setPeriod}
          onAgentChange={setAgentFilter}
        />
      )}

      <DiskDrawer
        disk={drawerDisk}
        canManage={canManage}
        onClose={() => setDrawerDisk(null)}
        onOpenModal={() => {
          setModalDisk(drawerDisk);
          setDrawerDisk(null);
        }}
      />

      {modalDisk && (
        <DiskDetailModal
          disk={modalDisk}
          canManage={canManage}
          onClose={() => setModalDisk(null)}
          onSaved={() => {
            setModalDisk(null);
            void load();
          }}
        />
      )}
    </div>
  );
}
