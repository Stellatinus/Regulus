import { type Agent, type AptRunServer, type AptScope, type AptServer, type AptStatus } from "../api";
import { catalogs, useT, type MessageKey } from "../i18n";

// The hub's own server has this id (internal/hub, BuiltinAgentID).
const HUB_ID = "local";

export interface ServerRow {
  id: string;
  name: string;
  online: boolean;
  version: string;
  isHub: boolean;
  updateOnly: boolean;
  // When the server last told the hub its version (it says it when it
  // connects); null when it has not, so a version is never shown as current
  // without a report behind it (#695).
  reportedAt: string | null;
}

export function rowsOf(agents: Agent[] | null, apt: AptStatus | null): ServerRow[] {
  const rows: ServerRow[] = [];
  const seen = new Set<string>();
  for (const a of Array.isArray(agents) ? agents : []) {
    if (a.status === "revoked") continue;
    seen.add(a.id);
    rows.push({
      id: a.id,
      name: a.name || a.hostname || a.id,
      online: a.status === "connected" && !a.update_only,
      version: a.version,
      isHub: a.id === HUB_ID,
      updateOnly: a.update_only === true,
      reportedAt: a.version ? (a.connected_at ?? a.last_seen_at ?? null) : null,
    });
  }
  // Servers the packages endpoint knows and the list does not (the list could
  // not be read): they are connected, since the hub only lists those.
  for (const s of Array.isArray(apt?.servers) ? apt.servers : []) {
    if (seen.has(s.id)) continue;
    rows.push({
      id: s.id,
      name: s.hostname || s.id,
      online: true,
      version: "",
      isHub: s.id === HUB_ID,
      updateOnly: false,
      reportedAt: null,
    });
  }
  rows.sort((a, b) =>
    a.isHub !== b.isHub
      ? a.isHub
        ? -1
        : 1
      : a.name.localeCompare(b.name),
  );
  return rows;
}

// aptCount is what an apply of this scope would upgrade on the server; for the
// scope "selected" it is the packages chosen on it that it still lists.
export const aptCount = (
  s: AptServer | undefined,
  scope: AptScope,
  selection?: Record<string, string[]>,
) => {
  if (!s || !s.reporting || !s.supported) return 0;
  if (scope === "selected") {
    const chosen = new Set(selection?.[s.id] ?? []);
    return s.packages.filter((p) => chosen.has(p.name)).length;
  }
  return scope === "security" ? s.security : s.upgradable;
};

export function runMessage(
  t: ReturnType<typeof useT>,
  s: AptRunServer,
): string | undefined {
  if (!s.message && !s.code) return undefined;
  const key = `updates.apt.msg.${s.code ?? ""}`;
  return s.code && key in catalogs.en
    ? t(key as MessageKey, s.args ?? {})
    : s.message;
}
