import type { DiskLifecycleStatus } from "../api";
import type { useT } from "../i18n";

export function statusVariant(status: DiskLifecycleStatus): "ok" | "warn" | "failed" | "off" {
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

export function formatMoney(cents: number, currency = "EUR"): string {
  return `${(cents / 100).toFixed(2)} ${currency}`;
}

export function formatDiskServer(agentId: string, t: ReturnType<typeof useT>): string {
  return agentId.startsWith("forgotten-") ? t("servers.disksPage.forgottenServer") : agentId;
}
