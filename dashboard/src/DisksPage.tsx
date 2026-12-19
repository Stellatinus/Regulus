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
import { Button, Field, Input, Modal, Notice, PageHeader, Select, StatusBadge, Table, Textarea } from "./components";
import { formatBytes } from "./format";
import { useT } from "./i18n";
import type { Session } from "./session";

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
        <section className="panel" style={{ marginBottom: 16 }}>
          <div className="cards-grid">
            <div className="stat-card">
              <div className="stat-label">{t("servers.disksPage.report.total")}</div>
              <div className="stat-value">{reports.total_disks}</div>
              <div className="muted small">
                {reports.active_disks} {t("servers.disksPage.status.active").toLowerCase()} · {reports.not_seen_disks}{" "}
                {t("servers.disksPage.status.not_seen").toLowerCase()} · {reports.retired_disks + reports.failed_disks}{" "}
                {t("servers.disksPage.status.retired").toLowerCase()}
              </div>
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
                <div className="muted small">{formatMoney(reports.total_spent_cents, reports.currency)}</div>
              )}
            </div>
          </div>
          <p className="muted small" style={{ marginTop: 8 }}>{t("servers.disksPage.report.estimate")}</p>
        </section>
      )}

      <section className="panel">
        <div className="toolbar" style={{ display: "flex", gap: 8, flexWrap: "wrap", marginBottom: 12 }}>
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
        </div>

        {loading ? (
          <p className="muted">{t("servers.disksPage.loading")}</p>
        ) : shown.length === 0 ? (
          <p className="muted">{t("servers.disksPage.empty")}</p>
        ) : (
          <Table
            rows={shown}
            rowKey={(d) => d.key}
            columns={[
              {
                key: "disk",
                header: t("servers.disksPage.col.disk"),
                render: (d) => (
                  <button type="button" className="link-btn" onClick={() => setSelected(d)}>
                    <strong>{[d.vendor, d.model].filter(Boolean).join(" ") || d.device}</strong>
                    <div className="muted mono small">
                      {d.device} · {d.size_bytes ? formatBytes(d.size_bytes) : "-"} · {d.serial || d.key}
                    </div>
                  </button>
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
      </section>

      {ranking && (
        <section className="panel" style={{ marginTop: 16 }}>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", flexWrap: "wrap", gap: 8, marginBottom: 12 }}>
            <div>
              <h3>{t("servers.disksPage.usage.title")}</h3>
              <p className="muted small">{t("servers.disksPage.usage.subtitle")}</p>
            </div>
            <div style={{ display: "flex", gap: 8, flexWrap: "wrap", alignItems: "center" }}>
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
            </div>
          </div>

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

          <h4 style={{ marginTop: 12 }}>{t("servers.disksPage.usage.rankingTitle")}</h4>
          {(ranking.ranking ?? []).length === 0 ? (
            <p className="muted">{t("servers.disksPage.usage.rankingEmpty")}</p>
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

          <h4 style={{ marginTop: 16 }}>{t("servers.disksPage.usage.spaceTitle")}</h4>
          <p className="muted small">{t("servers.disksPage.usage.spaceNote")}</p>
          {(ranking.services_space ?? []).length === 0 ? (
            <p className="muted">{t("servers.disksPage.usage.spaceEmpty")}</p>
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
        </section>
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
      <p className="muted mono small">{disk.key}</p>
      {err && <Notice kind="error">{err}</Notice>}

      {canManage && (
        <form onSubmit={handleSave} style={{ display: "grid", gap: 10, marginTop: 12, marginBottom: 16 }}>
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
          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8 }}>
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
          </div>
          <Field label={t("servers.disksPage.field.notes")}>
            <Textarea rows={2} value={notes} onChange={(e) => setNotes(e.target.value)} />
          </Field>
          <div style={{ display: "flex", gap: 8 }}>
            <Button type="submit" variant="primary" disabled={saving}>{t("servers.disksPage.save")}</Button>
            <Button type="button" variant="default" onClick={onClose}>{t("servers.disksPage.close")}</Button>
          </div>
        </form>
      )}

      <h4>{t("servers.disksPage.ioHistory")}</h4>
      {!ioHistory || ioHistory.points.length === 0 ? (
        <p className="muted">{t("servers.disksPage.ioHistoryEmpty")}</p>
      ) : (
        <div style={{ marginBottom: 16 }}>
          <p className="muted small">
            {ioHistory.source === "smart" ? t("servers.disksPage.ioSource.smart") : t("servers.disksPage.ioSource.kernel")}
          </p>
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
        </div>
      )}

      <h4>{t("servers.disksPage.timeline")}</h4>
      {events === null ? (
        <p className="muted">{t("servers.disksPage.loading")}</p>
      ) : events.length === 0 ? (
        <p className="muted">{t("servers.disksPage.timelineEmpty")}</p>
      ) : (
        <ul className="plain">
          {events.map((ev) => (
            <li key={ev.id} className="small" style={{ padding: "4px 0" }}>
              <span className="mono">{ev.at}</span> — <strong>{ev.event}</strong>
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
