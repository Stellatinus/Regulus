import { useCallback, useEffect, useState } from "react";
import {
  can,
  fetchAllDisks,
  fetchDiskEvents,
  updateDiskLifecycle,
  type DiskEvent,
  type DiskLifecycleRecord,
  type DiskLifecycleStatus,
  type DiskReports,
} from "./api";
import { Button, Modal, Notice, PageHeader, StatusBadge, Table } from "./components";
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

  const q = query.trim().toLowerCase();
  const shown = disks.filter((d) => {
    if (filter !== "all" && d.status !== filter) return false;
    if (!q) return true;
    return `${d.model} ${d.vendor} ${d.serial} ${d.agent} ${d.device} ${d.key}`.toLowerCase().includes(q);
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
          <input
            type="search"
            className="input"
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
              { key: "server", header: t("servers.disksPage.col.server"), className: "mono", render: (d) => d.agent },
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
          <label>
            {t("servers.disksPage.field.status")}
            <select className="input" value={status} onChange={(e) => setStatus(e.target.value as DiskLifecycleStatus)}>
              {(["active", "not_seen", "retired", "failed"] as const).map((s) => (
                <option key={s} value={s}>{t(`servers.disksPage.status.${s}`)}</option>
              ))}
            </select>
          </label>
          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8 }}>
            <label>
              {t("servers.disksPage.field.purchaseDate")}
              <input className="input" type="date" value={purchaseDate} onChange={(e) => setPurchaseDate(e.target.value)} />
            </label>
            <label>
              {t("servers.disksPage.field.warrantyEnd")}
              <input className="input" type="date" value={warrantyEnd} onChange={(e) => setWarrantyEnd(e.target.value)} />
            </label>
            <label>
              {t("servers.disksPage.field.price")}
              <input className="input" type="number" step="0.01" min="0" value={price} onChange={(e) => setPrice(e.target.value)} />
            </label>
            <label>
              {t("servers.disksPage.field.currency")}
              <input className="input" value={currency} maxLength={8} onChange={(e) => setCurrency(e.target.value)} />
            </label>
          </div>
          <label>
            {t("servers.disksPage.field.notes")}
            <textarea className="input" rows={2} value={notes} onChange={(e) => setNotes(e.target.value)} />
          </label>
          <div style={{ display: "flex", gap: 8 }}>
            <Button type="submit" variant="primary" disabled={saving}>{t("servers.disksPage.save")}</Button>
            <Button type="button" variant="default" onClick={onClose}>{t("servers.disksPage.close")}</Button>
          </div>
        </form>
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
              {ev.from_agent && ev.to_agent ? ` (${ev.from_agent} → ${ev.to_agent})` : ev.agent_id ? ` (${ev.agent_id})` : ""}
              {ev.actor ? ` · ${ev.actor}` : ""}
              {ev.note ? `: ${ev.note}` : ""}
            </li>
          ))}
        </ul>
      )}
    </Modal>
  );
}
