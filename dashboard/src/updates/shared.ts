import { formatDateTime } from "../time";
// The detail of an index problem is a version or a time (RFC 3339): a time is
// shown in the viewer's own format.
export function formatIndexDetail(detail?: string): string {
  if (!detail) return "";
  const ms = /^\d{4}-\d\d-\d\dT/.test(detail) ? Date.parse(detail) : NaN;
  return Number.isNaN(ms) ? detail : formatDateTime(ms);
}

// What the levels mean (alpha, beta, stable; major, minor, tiny). The docs on
// GitHub until Regulus has a site of its own (#666).
export const LEVELS_DOC_URL =
  "https://github.com/Stellatinus/Regulus/blob/main/docs/release-levels.md";

export const POLL_MS = 2000;

// How often the servers section asks again while no rollout runs: a server
// that connects after the hub restarted (or was updated) must show up without
// a reload (#531). The Nodes page reads its list at the same pace.
export const IDLE_POLL_MS = 5000;
