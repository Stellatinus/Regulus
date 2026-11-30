import { useEffect, useState } from "react";
import { ApiError, fetchMetrics, fetchMetricsRange, type MetricsPoint } from "./api";
import { useSession } from "./session";

// The ranges a chart can show, in minutes. The first is drawn from the live
// stream; one hour from the hub's averaged reports in memory (#330); the longer
// ones from the tiers the hub stores in its database (#416): 24 hours, 7 days
// and 90 days.
export const CHART_RANGES = [10, 60, 1440, 10080, 129600] as const;
export type ChartRange = (typeof CHART_RANGES)[number];

// How many buckets a long chart asks for: enough for the width of a chart, few
// enough that one answer stays small (the hub caps a series at 3600 reports).
export const BUCKETS = 450;

// stepSeconds is the bucket length for a window: about BUCKETS buckets, at
// least the shortest step the hub accepts (1 s).
export const stepSeconds = (windowMs: number): number => Math.max(1, Math.ceil(windowMs / 1000 / BUCKETS));

// How often a long chart asks again: once per bucket, and not more than every
// 10 seconds.
const refreshMs = (windowMs: number): number => Math.max(windowMs > MEMORY_MINUTES * 60_000 ? 60 : 10, stepSeconds(windowMs)) * 1000;

// MEMORY_MINUTES is the longest range the hub's memory holds.
export const MEMORY_MINUTES = 60;

export interface BucketedSeries {
  points: MetricsPoint[];
  times: number[];
  // For a stored range: how long the hub keeps the source it read, in seconds
  // (0 when unknown), so that the chart can say the range goes further back.
  retentionSeconds?: number;
  // The code of the hub's refusal, when it refused the range (history_off).
  errorCode?: string;
}

// useBucketedSeries loads the last windowMs of an agent as averaged buckets
// and loads them again every bucket. It never mixes in the live stream: a live
// report is one sample and a bucket is a mean, so putting them in one series
// would draw the newest minute at a different resolution (and, with a stale
// bucket, twice). The series is null until the first answer; with enabled
// false nothing is requested.
export function useBucketedSeries(agentId: string, windowMs: number, enabled: boolean): BucketedSeries | null {
  const [loaded, setLoaded] = useState<{ key: string; series: BucketedSeries } | null>(null);
  const session = useSession();
  const expired = session?.expired;
  const key = `${agentId}/${windowMs}`;

  useEffect(() => {
    if (!enabled) return undefined;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const stored = windowMs > MEMORY_MINUTES * 60_000;
    const load = () => {
      if (stored) {
        const to = new Date();
        fetchMetricsRange(agentId, new Date(to.getTime() - windowMs), to, stepSeconds(windowMs), controller.signal).then(
          (r) => {
            if (controller.signal.aborted) return;
            setLoaded({ key, series: { points: r.points, times: r.points.map((p) => Date.parse(p.at)), retentionSeconds: r.retentionSeconds } });
            timer = setTimeout(load, Math.max(60, r.stepSeconds) * 1000); // once per bucket
          },
          (err: unknown) => {
            if (controller.signal.aborted) return;
            if (err instanceof ApiError && err.status === 401) expired?.();
            if (err instanceof ApiError && err.code === "history_off") {
              setLoaded({ key, series: { points: [], times: [], errorCode: "history_off" } });
              return; // nothing will change by asking again
            }
            timer = setTimeout(load, refreshMs(windowMs)); // keep what is shown, try again
          },
        );
        return;
      }
      fetchMetrics(agentId, undefined, controller.signal, BUCKETS + 50, `${stepSeconds(windowMs)}s`).then(
        (points) => {
          if (controller.signal.aborted) return;
          const newest = points.length > 0 ? Date.parse(points[points.length - 1].at) : 0;
          // Only the window asked for: the hub may hold a little more.
          const from = newest - windowMs;
          const inWindow = points.filter((p) => Date.parse(p.at) >= from);
          setLoaded({ key, series: { points: inWindow, times: inWindow.map((p) => Date.parse(p.at)) } });
          timer = setTimeout(load, refreshMs(windowMs));
        },
        (err: unknown) => {
          if (controller.signal.aborted) return;
          if (err instanceof ApiError && err.status === 401) expired?.();
          timer = setTimeout(load, refreshMs(windowMs)); // keep what is shown, try again
        },
      );
    };
    load();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [agentId, windowMs, enabled, key, expired]);

  return enabled && loaded?.key === key ? loaded.series : null;
}
