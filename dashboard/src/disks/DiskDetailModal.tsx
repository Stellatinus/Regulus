import { useEffect, useState } from "react";
import {
  fetchDiskEvents,
  fetchDiskIOHistory,
  updateDiskLifecycle,
  type DiskEvent,
  type DiskIOHistoryResponse,
  type DiskLifecycleRecord,
  type DiskLifecycleStatus,
} from "../api";
import { Chart } from "../Chart";
import { Box, Button, Field, Input, Modal, Notice, Row, Select, Stack, Text, Textarea } from "../components";
import { formatBytes } from "../format";
import { useT } from "../i18n";
import { formatDiskServer } from "./diskFormat";

export function DiskDetailModal({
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

      {disk.smart_values && disk.smart_values.length > 0 && (
        <Box mb={16}>
          <h4>{t("servers.disksPage.smart.paramsTitle")}</h4>
          <div className="cards-grid">
            {disk.smart_values.map((sv, idx) => (
              <div key={sv.metric || sv.name || idx} className="stat-card">
                <div className="stat-label">{sv.name || sv.metric}</div>
                <div className="stat-value">
                  {sv.raw !== undefined ? `${sv.raw}${sv.unit ? ` ${sv.unit}` : ""}` : sv.value ?? "-"}
                </div>
              </div>
            ))}
          </div>
        </Box>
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
