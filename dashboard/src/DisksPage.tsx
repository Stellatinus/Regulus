import { useCallback, useEffect, useState } from "react";
import {
  can,
  fetchAllDisks,
  fetchDiskEvents,
  fetchDiskIOHistory,
  fetchDiskUsageRanking,
  updateDiskLifecycle,
  type DiskEvent,
  type DiskIOHistoryResponse,
  type DiskLifecycleRecord,
  type DiskLifecycleStatus,
  type DiskReports,
  type DiskUsageRankingResponse,
} from "./api";
import { Chart } from "./Chart";
import { Button, Field, Input, Modal, Notice, PageHeader, Select, StatusBadge, Table, Textarea, Text, Card, Row, Stack, Box } from "./components";
import { formatBytes } from "./format";
import { useT } from "./i18n";
import type { Session } from "./session";

// Over 300 lines on purpose: the disk list, the usage ranking and the one dialog of a
// disk, which share the status words and the formats.

function statusVariant(status: DiskLifecycleStatus): "ok" | "warn" | "failed" | "off" {
  switch (status) {
    case "active":
      return "ok";
    case "not_seen":
      return "warn";
    case "failed":
      return "failed";
    default:
      return "off";
  }
}

function formatMoney(cents: number, currency = "EUR"): string {
  return `${(cents / 100).toFixed(2)} ${currency}`;
}

function formatDiskServer(agentId: string, t: ReturnType<typeof useT>): string {
  return agentId.startsWith("forgotten-") ? t("servers.disksPage.forgottenServer") : agentId;
}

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
        <Card as="section" variant="panel" mt={16}>
          <Row justify="between" align="center" wrap gap={8} mb={12}>
            <div>
              <h3>{t("servers.disksPage.usage.title")}</h3>
              <Text as="p" tone="muted" small>{t("servers.disksPage.usage.subtitle")}</Text>
            </div>
            <Row gap={8} wrap align="center">
              {(["1h", "24h", "7d", "30d"] as const).map((p) => (
                <Button key={p} variant={period === p ? "primary" : "default"} onClick={() => setPeriod(p)}>
                  {p}
                </Button>
              ))}
              <Select
                aria-label={t("servers.disksPage.usage.serverFilter")}
                value={agentFilter}
                onChange={(e) => setAgentFilter(e.target.value)}
                options={[
                  { value: "", label: t("servers.disksPage.usage.allServers") },
                  ...(ranking.agents ?? []).map((a) => ({ value: a.agent, label: a.agent })),
                ]}
              />
            </Row>
          </Row>

          {(() => {
            const agentsList = ranking.agents ?? [];
            const noCgroup = agentsList.filter((a) => a.cgroup_io_state === "not_enabled" || a.cgroup_io_state === "unavailable").map((a) => a.agent);
            const notReported = agentsList.filter((a) => a.cgroup_io_state === "not_reported").map((a) => a.agent);
            return (
              <>
                {noCgroup.length > 0 && (
                  <Notice kind="info">{t("servers.disksPage.usage.cgroupUnavailable", { servers: noCgroup.join(", ") })}</Notice>
                )}
                {notReported.length > 0 && (
                  <Notice kind="info">{t("servers.disksPage.usage.notReported", { servers: notReported.join(", ") })}</Notice>
                )}
              </>
            );
          })()}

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

function DiskDetailModal({
  disk,
  canManage,
  onClose,
  onSaved,
}: {
  disk: DiskLifecycleRecord;
  canManage: boolean;
  onClose: () => void;
  onSaved: () => void;
}) {
  const t = useT();
  const [events, setEvents] = useState<DiskEvent[] | null>(null);
  const [ioHistory, setIoHistory] = useState<DiskIOHistoryResponse | null>(null);
  const [status, setStatus] = useState<DiskLifecycleStatus>(disk.status);
  const [purchaseDate, setPurchaseDate] = useState(disk.purchase_date ?? "");
  const [price, setPrice] = useState(disk.price_cents ? String(disk.price_cents / 100) : "");
  const [currency, setCurrency] = useState(disk.currency || "EUR");
  const [warrantyEnd, setWarrantyEnd] = useState(disk.warranty_end ?? "");
  const [notes, setNotes] = useState(disk.notes ?? "");
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  useEffect(() => {
    const c = new AbortController();
    fetchDiskEvents(disk.key, c.signal)
      .then(setEvents)
      .catch(() => setEvents([]));
    fetchDiskIOHistory(disk.key, undefined, c.signal)
      .then(setIoHistory)
      .catch(() => setIoHistory(null));
    return () => c.abort();
  }, [disk.key]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setErr(null);
    try {
      const cents = price.trim() === "" ? 0 : Math.round(Number(price) * 100);
      await updateDiskLifecycle(disk.key, {
        status,
        purchase_date: purchaseDate,
        price_cents: Number.isFinite(cents) ? cents : 0,
        currency,
        warranty_end: warrantyEnd,
        notes,
      });
      onSaved();
    } catch (e2) {
      setErr((e2 as Error).message || "Failed to save");
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal labelId="disk-detail-title" onClose={onClose}>
      <h3 id="disk-detail-title">{[disk.vendor, disk.model].filter(Boolean).join(" ") || disk.device}</h3>
      <Text as="p" tone="muted" mono small>{disk.key}</Text>
      {err && <Notice kind="error">{err}</Notice>}

      {canManage && (
        <Stack as="form" onSubmit={handleSave} gap={10} mt={12} mb={16}>
          <h4>{t("servers.disksPage.editTitle")}</h4>
          <Field label={t("servers.disksPage.field.status")}>
            <Select
              value={status}
              onChange={(e) => setStatus(e.target.value as DiskLifecycleStatus)}
              options={(["active", "not_seen", "retired", "failed"] as const).map((s) => ({
                value: s,
                label: t(`servers.disksPage.status.${s}`),
              }))}
            />
          </Field>
          <Stack columns="1fr 1fr" gap={8}>
            <Field label={t("servers.disksPage.field.purchaseDate")}>
              <Input type="date" value={purchaseDate} onChange={(e) => setPurchaseDate(e.target.value)} />
            </Field>
            <Field label={t("servers.disksPage.field.warrantyEnd")}>
              <Input type="date" value={warrantyEnd} onChange={(e) => setWarrantyEnd(e.target.value)} />
            </Field>
            <Field label={t("servers.disksPage.field.price")}>
              <Input type="number" step="0.01" min="0" value={price} onChange={(e) => setPrice(e.target.value)} />
            </Field>
            <Field label={t("servers.disksPage.field.currency")}>
              <Input value={currency} maxLength={8} onChange={(e) => setCurrency(e.target.value)} />
            </Field>
          </Stack>
          <Field label={t("servers.disksPage.field.notes")}>
            <Textarea rows={2} value={notes} onChange={(e) => setNotes(e.target.value)} />
          </Field>
          <Row gap={8}>
            <Button type="submit" variant="primary" disabled={saving}>{t("servers.disksPage.save")}</Button>
            <Button type="button" variant="default" onClick={onClose}>{t("servers.disksPage.close")}</Button>
          </Row>
        </Stack>
      )}

      <h4>{t("servers.disksPage.ioHistory")}</h4>
      {!ioHistory || ioHistory.points.length === 0 ? (
        <Text as="p" tone="muted">{t("servers.disksPage.ioHistoryEmpty")}</Text>
      ) : (
        <Box mb={16}>
          <Text as="p" tone="muted" small>
            {ioHistory.source === "smart" ? t("servers.disksPage.ioSource.smart") : t("servers.disksPage.ioSource.kernel")}
          </Text>
          <Chart
            title={t("servers.disksPage.ioHistory")}
            times={ioHistory.points.map((p) => new Date(p.at).getTime())}
            series={[
              { label: t("servers.disksPage.ioWritten"), values: ioHistory.points.map((p) => p.write_bytes) },
              ...(ioHistory.source === "kernel"
                ? [{ label: t("servers.disksPage.ioRead"), values: ioHistory.points.map((p) => p.read_bytes) }]
                : []),
            ]}
            formatValue={formatBytes}
          />
        </Box>
      )}

      <h4>{t("servers.disksPage.timeline")}</h4>
      {events === null ? (
        <Text as="p" tone="muted">{t("servers.disksPage.loading")}</Text>
      ) : events.length === 0 ? (
        <Text as="p" tone="muted">{t("servers.disksPage.timelineEmpty")}</Text>
      ) : (
        <ul className="plain">
          {events.map((ev) => (
            <li key={ev.id} className="small event-line">
              <Text mono>{ev.at}</Text> — <strong>{ev.event}</strong>
              {ev.from_agent && ev.to_agent
                ? ` (${formatDiskServer(ev.from_agent, t)} → ${formatDiskServer(ev.to_agent, t)})`
                : ev.agent_id
                  ? ` (${formatDiskServer(ev.agent_id, t)})`
                  : ""}
              {ev.actor ? ` · ${ev.actor}` : ""}
              {ev.note ? `: ${ev.note}` : ""}
            </li>
          ))}
        </ul>
      )}
    </Modal>
  );
}
