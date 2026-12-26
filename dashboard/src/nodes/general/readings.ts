import { formatBytes, formatRate } from "../../format";
import type { Agent, MetricsPoint } from "../../api";
import type { Translator } from "../../widgets/registry";
import { busiestGpu, diskPercent, netRates, type MetricCard } from "../../telemetry";

export type Latest = MetricsPoint | undefined;

// readings are what the sparkline says at each of its points: the value of that
// report with its unit, and its time (#615).
export function readings(card: MetricCard, t: Translator): { at: number; text: string }[] {
  return card.samples.map(({ at, report }) => {
    switch (card.id) {
      case "cpu":
        return { at, text: `${Math.round(report.cpu_percent ?? 0)}%` };
      case "ram": {
        const pct = report.memory_total_bytes > 0 ? Math.round((100 * report.memory_used_bytes) / report.memory_total_bytes) : 0;
        return { at, text: `${pct}% (${t("nodes.metric.ramSub", { used: formatBytes(report.memory_used_bytes), total: formatBytes(report.memory_total_bytes) })})` };
      }
      case "disk":
        return { at, text: `${Math.round(diskPercent(report) ?? 0)}%` };
      case "net": {
        const r = netRates(report);
        return { at, text: t("nodes.metric.netSub", { down: formatRate(r.down ?? 0), up: formatRate(r.up ?? 0) }) };
      }
      case "gpu": {
        const g = busiestGpu(report);
        const text = g ? `${Math.round(g.usage_percent)}% (${t("nodes.metric.ramSub", { used: formatBytes(g.vram_used_bytes), total: formatBytes(g.vram_total_bytes) })})` : "—";
        return { at, text };
      }
    }
  });
}

export function netValue(latest: Latest): string {
  if (!latest) return "—";
  const r = netRates(latest);
  return formatRate((r.down ?? 0) + (r.up ?? 0));
}

export function caption(card: MetricCard, agent: Agent, latest: Latest, t: Translator): string {
  if (card.unreadable) return t("servers.metrics.notAvailable");
  if (!latest) return t("servers.widget.waiting");
  if (card.notReported) return t("nodes.metric.notReported");
  if (!card.available) return t("servers.metrics.notAvailable");
  switch (card.id) {
    case "cpu":
      return agent.cpu_count ? t("nodes.metric.cpuSub", { count: agent.cpu_count }) : "";
    case "ram":
      return t("nodes.metric.ramSub", { used: formatBytes(latest.memory_used_bytes), total: formatBytes(latest.memory_total_bytes) });
    case "disk":
      return t("nodes.metric.diskSub", { count: latest.disks.length });
    case "net": {
      const r = netRates(latest);
      return t("nodes.metric.netSub", { down: formatRate(r.down ?? 0), up: formatRate(r.up ?? 0) });
    }
    case "gpu": {
      const g = busiestGpu(latest);
      if (!g) return "";
      const vram = t("nodes.metric.ramSub", { used: formatBytes(g.vram_used_bytes), total: formatBytes(g.vram_total_bytes) });
      const count = latest.gpus?.length ?? 0;
      return [count > 1 ? t("nodes.metric.gpuBusiest", { count }) : "", g.name, vram].filter(Boolean).join(" · ");
    }
  }
}
