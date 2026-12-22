import { useCallback, useEffect, useState } from "react";
import { ApiError, fetchAgentSmart, fetchDiskSmartHistory, type Disk, type SmartAgent, type SmartDisk, type SmartHistory, type SmartPoint } from "./api";
import { Chart } from "./Chart";
import { Button, Notice, StatusBadge, Table, type StatusState, Text } from "./components";
import { formatBytes } from "./format";
import { useT, type MessageKey } from "./i18n";
import { useSession } from "./session";

// DiskHealth shows the S.M.A.R.T. health of a server's disks (#149,
// docs/disk-health.md) under the Physical disks panel: why there is none when
// the server cannot read it (no helper, not turned on, no smartctl, an agent
// too old), each disk's last verdict, and a disk's history as charts with a
// straight trend line (no prediction). It never shows a value the drive did
// not report. Rendered only for a role with inventory.read; each load is
// audited by the hub.

type Load<T> = { kind: "loading" } | { kind: "error"; message: string } | { kind: "ready"; data: T };

function useLoad<T>(load: (signal: AbortSignal) => Promise<T>): Load<T> {
  const session = useSession();
  const expired = session?.expired;
  const [state, setState] = useState<Load<T>>({ kind: "loading" });
  useEffect(() => {
    const controller = new AbortController();
    load(controller.signal).then(
      (data) => setState({ kind: "ready", data }),
      (err: unknown) => {
        if (controller.signal.aborted) return;
        if (err instanceof ApiError && err.status === 401) {
          expired?.();
          return;
        }
        setState({ kind: "error", message: err instanceof Error ? err.message : String(err) });
      },
    );
    return () => controller.abort();
  }, [load, expired]);
  return state;
}

// The states of a server that has no health to show, with their text.
const SERVER_STATES: Record<string, MessageKey> = {
  not_reported: "servers.health.state.not_reported",
  no_helper: "servers.health.state.no_helper",
  not_granted: "servers.health.state.not_granted",
  smartctl_missing: "servers.health.state.smartctl_missing",
  helper_failed: "servers.health.state.helper_failed",
  disabled: "servers.health.state.disabled",
};

// The metrics drawn, in order; the bytes written are derived below.
const CHARTS: { metric: string; label: MessageKey; unit: "count" | "percent" | "celsius" | "bytes" | "normalized" }[] = [
  { metric: "percentage_used", label: "servers.health.metric.percentage_used", unit: "percent" },
  { metric: "wear_leveling", label: "servers.health.metric.wear_leveling", unit: "normalized" },
  { metric: "bytes_written", label: "servers.health.metric.bytes_written", unit: "bytes" },
  { metric: "temperature_celsius", label: "servers.health.metric.temperature_celsius", unit: "celsius" },
  { metric: "reallocated_sectors", label: "servers.health.metric.reallocated_sectors", unit: "count" },
  { metric: "pending_sectors", label: "servers.health.metric.pending_sectors", unit: "count" },
  { metric: "offline_uncorrectable", label: "servers.health.metric.offline_uncorrectable", unit: "count" },
  { metric: "reported_uncorrectable", label: "servers.health.metric.reported_uncorrectable", unit: "count" },
  { metric: "media_errors", label: "servers.health.metric.media_errors", unit: "count" },
  { metric: "crc_errors", label: "servers.health.metric.crc_errors", unit: "count" },
  { metric: "uncorrected_read_errors", label: "servers.health.metric.uncorrected_read_errors", unit: "count" },
  { metric: "uncorrected_write_errors", label: "servers.health.metric.uncorrected_write_errors", unit: "count" },
  { metric: "available_spare", label: "servers.health.metric.available_spare", unit: "percent" },
];

// bytesWritten derives bytes from what the drive reports, only where the
// unit is known: NVMe data units are 512,000 bytes (the specification), ATA
// attribute 241 counts logical blocks of the reported size, SCSI reports
// gigabytes. Anything else has no value.
export function bytesWritten(p: SmartPoint): number | null {
  const v = p.values;
  if (v.data_units_written !== undefined) return v.data_units_written * 512_000;
  if (v.lbas_written !== undefined && p.block_size) return v.lbas_written * p.block_size;
  if (v.gigabytes_written !== undefined) return v.gigabytes_written * 1e9;
  return null;
}

// valueOf is what a chart draws for a metric at one point: the raw value, the
// normalized one for a wear indicator, or the derived bytes.
export function valueOf(p: SmartPoint, metric: string): number | null {
  if (metric === "bytes_written") return bytesWritten(p);
  if (metric === "wear_leveling") return p.normalized?.wear_leveling ?? null;
  const v = p.values[metric];
  return v === undefined ? null : v;
}

// trend is the least-squares straight line through the values, evaluated at
// each time; null where there is no value, and all null with fewer than two.
export function trend(times: number[], values: (number | null)[]): (number | null)[] {
  const pts = times.map((t, i) => [t, values[i]] as const).filter((p): p is readonly [number, number] => p[1] !== null);
  if (pts.length < 2) return values.map(() => null);
  const n = pts.length;
  const mx = pts.reduce((s, p) => s + p[0], 0) / n;
  const my = pts.reduce((s, p) => s + p[1], 0) / n;
  let num = 0;
  let den = 0;
  for (const [x, y] of pts) {
    num += (x - mx) * (y - my);
    den += (x - mx) * (x - mx);
  }
  const slope = den === 0 ? 0 : num / den;
  return times.map((t, i) => (values[i] === null ? null : Math.max(0, my + slope * (t - mx))));
}

function verdictBadge(d: SmartDisk, t: ReturnType<typeof useT>) {
  const [state, key]: [StatusState, MessageKey] =
    d.status === "ok"
      ? d.verdict === "failed"
        ? ["failed", "servers.health.verdict.failed"]
        : d.verdict === "passed"
          ? ["ok", "servers.health.verdict.passed"]
          : ["never", "servers.health.verdict.none"]
      : d.status === "no_smart"
        ? ["off", "servers.health.status.no_smart"]
        : d.status === "standby"
          ? ["off", "servers.health.status.standby"]
          : ["warn", "servers.health.status.error"];
  return (
    <StatusBadge state={state} title={d.message || undefined}>
      {t(key)}
    </StatusBadge>
  );
}

export function DiskHealth({ serverId, disks }: { serverId: string; disks: Disk[] }) {
  const t = useT();
  const load = useCallback((signal: AbortSignal) => fetchAgentSmart(serverId, signal), [serverId]);
  const health = useLoad<SmartAgent>(load);
  const [open, setOpen] = useState<string | null>(null);

  if (health.kind === "loading") return <p>{t("servers.health.loading")}</p>;
  if (health.kind === "error") return <Notice kind="error">{t("servers.health.loadError", { message: health.message })}</Notice>;
  const h = health.data;
  const why = SERVER_STATES[h.state];
  // Only the disks the panel shows, in its order, so a disk is never shown
  // under a server it is not in.
  const byKey = new Map(h.disks.map((d) => [d.key, d]));
  const rows = disks.map((d) => byKey.get(d.key)).filter((d): d is SmartDisk => d !== undefined);
  return (
    <div className="disk-health">
      <h4>{t("servers.health.title")}</h4>
      {(why || h.state !== "ok") && (
        <Notice kind={h.state === "helper_failed" ? "warn" : "info"} box>
          {why ? t(why) : t("servers.health.state.other", { state: h.state })}
          {h.message && h.state !== "not_reported" ? ` (${h.message})` : ""}
        </Notice>
      )}
      {h.state === "ok" && rows.length === 0 && <p>{t("servers.health.none")}</p>}
      {rows.length > 0 && (
        <Table
          rows={rows}
          rowKey={(d) => d.key}
          columns={[
            { key: "device", header: t("servers.disks.column.device"), className: "mono", render: (d) => d.device },
            {
              key: "health",
              header: t("servers.health.column.health"),
              render: (d) => (
                <>
                  {verdictBadge(d, t)}
                  {d.status !== "ok" && d.message ? <Text tone="muted"> {d.message}</Text> : null}
                </>
              ),
            },
            {
              key: "hours",
              header: t("servers.health.column.hours"),
              render: (d) => {
                const hours = d.values.find((v) => v.metric === "power_on_hours");
                return hours ? t("servers.health.hours", { hours: hours.raw }) : "-";
              },
            },
            {
              key: "temperature",
              header: t("servers.health.column.temperature"),
              render: (d) => {
                const temp = d.values.find((v) => v.metric === "temperature_celsius");
                return temp ? t("servers.health.celsius", { value: temp.raw }) : "-";
              },
            },
            {
              key: "history",
              header: t("servers.health.column.history"),
              render: (d) =>
                d.status === "ok" ? (
                  <Button variant="link" aria-expanded={open === d.key} onClick={() => setOpen(open === d.key ? null : d.key)}>
                    {open === d.key ? t("servers.health.hide") : t("servers.health.show")}
                  </Button>
                ) : (
                  "-"
                ),
            },
          ]}
        />
      )}
      {open && <DiskHealthHistory key={open} diskKey={open} device={byKey.get(open)?.device ?? ""} />}
    </div>
  );
}

function format(unit: string, t: ReturnType<typeof useT>) {
  return (v: number) => {
    if (unit === "bytes") return formatBytes(v);
    if (unit === "celsius") return t("servers.health.celsius", { value: Math.round(v) });
    if (unit === "percent") return `${Math.round(v)}%`;
    return String(Math.round(v));
  };
}

export function DiskHealthHistory({ diskKey, device }: { diskKey: string; device: string }) {
  const t = useT();
  const load = useCallback((signal: AbortSignal) => fetchDiskSmartHistory(diskKey, 500, signal), [diskKey]);
  const hist = useLoad<SmartHistory>(load);
  if (hist.kind === "loading") return <p>{t("servers.health.historyLoading")}</p>;
  if (hist.kind === "error") return <Notice kind="error">{t("servers.health.loadError", { message: hist.message })}</Notice>;
  const h = hist.data;
  const times = h.points.map((p) => Date.parse(p.at));
  const span = times.length > 1 ? times[times.length - 1] - times[0] : 0;
  const days = Math.max(1, Math.round(span / 86_400_000));
  const charts = CHARTS.map((c) => ({ ...c, values: h.points.map((p) => valueOf(p, c.metric)) })).filter((c) => c.values.some((v) => v !== null));
  return (
    <section className="disk-health-history" aria-label={t("servers.health.historyOf", { device })}>
      <h4>{t("servers.health.historyOf", { device })}</h4>
      <Text as="p" tone="muted">
        {t("servers.health.historyNote", { samples: h.total, days: h.retention_days })}
        {h.thinned ? ` ${t("servers.health.thinned", { points: h.points.length })}` : ""}
      </Text>
      {h.points.length < 2 ? (
        <p>{t("servers.health.historyShort")}</p>
      ) : (
        charts.map((c) => (
          <div key={c.metric} className="disk-health-chart">
            <h5>
              {t(c.label)} <Text tone="muted" mono>{c.metric === "bytes_written" ? "" : h.sources[c.metric]}</Text>
            </h5>
            <Chart
              title={t(c.label)}
              times={times}
              series={[
                { label: t(c.label), values: c.values },
                { label: t("servers.health.trend"), values: trend(times, c.values) },
              ]}
              minTop={c.unit === "count" ? 1 : undefined}
              formatValue={format(c.unit, t)}
              windowMs={Math.max(span, 1)}
              rangeLabel={t("servers.health.range", { days })}
            />
          </div>
        ))
      )}
    </section>
  );
}
