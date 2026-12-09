import { useState } from "react";
import { Chart, type ChartSeries } from "../Chart";
import type { MetricsPoint } from "../api";
import { CHART_RANGES, MEMORY_MINUTES, useBucketedSeries, type ChartRange } from "../history";
import type { MessageKey } from "../i18n";
import { useT } from "../i18n";
import { Select } from "../components";

interface Props {
  agentId: string;
  // The live window (the last 10 minutes, one point per report).
  live: { points: MetricsPoint[]; times: number[] };
  title: string;
  // The series for a window of reports: the live one or an averaged one.
  series: (points: MetricsPoint[]) => ChartSeries[];
  max?: number;
  minTop?: number;
  formatValue: (value: number) => string;
}

const RANGE_LABEL: Record<ChartRange, MessageKey> = {
  10: "servers.chart.range10",
  60: "servers.chart.range60",
  1440: "servers.chart.range1440",
  10080: "servers.chart.range10080",
  129600: "servers.chart.range129600",
};

// RangedChart is a Chart with a choice of range: 10 minutes come from the live
// stream, one hour from the hub's averaged reports (?step=, #330) and 24 hours,
// 7 days and 90 days from the tiers the hub stores (?from=&to=, #416).
export function RangedChart({ agentId, live, title, series, max, minTop, formatValue }: Props) {
  const t = useT();
  const [range, setRange] = useState<ChartRange>(CHART_RANGES[0]);
  const long = range !== CHART_RANGES[0];
  const bucketed = useBucketedSeries(agentId, range * 60_000, long);
  const shown = long ? bucketed : live;
  const stored = range > MEMORY_MINUTES;
  const kept = stored && bucketed?.retentionSeconds ? bucketed.retentionSeconds : 0;
  const keptText = kept >= 2 * 86400 ? t("servers.chart.unit.days", { n: Math.round(kept / 86400) }) : t("servers.chart.unit.hours", { n: Math.round(kept / 3600) });

  return (
    <>
      <label className="chart-range">
        <span className="visually-hidden">{t("servers.chart.range")}</span>
        <Select value={range} onChange={(e) => setRange(Number(e.target.value) as ChartRange)}>
          {CHART_RANGES.map((r) => (
            <option key={r} value={r}>
              {t(RANGE_LABEL[r])}
            </option>
          ))}
        </Select>
      </label>
      {bucketed?.errorCode && stored ? (
        <p className="chart-empty">{t("hub.error.history_off")}</p>
      ) : shown ? (
        <>
          <Chart
            title={title}
            times={shown.times}
            series={series(shown.points)}
            max={max}
            minTop={minTop}
            formatValue={formatValue}
            windowMs={range * 60_000}
            averaged={long}
            rangeLabel={stored ? t("servers.chart.rangeLabel", { range: t(RANGE_LABEL[range]) }) : undefined}
          />
          {kept > 0 && range * 60 > kept && <p className="chart-note">{t("servers.chart.beyondRetention", { kept: keptText })}</p>}
        </>
      ) : (
        <p className="chart-empty">{t("servers.chart.collecting")}</p>
      )}
    </>
  );
}
