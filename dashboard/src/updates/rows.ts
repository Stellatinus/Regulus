import { type Agent, type AptRunServer, type AptServer, type AptStatus } from "../api";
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

// aptCount is what an apply of this scope would upgrade on the server.
export const aptCount = (s: AptServer | undefined, scope: "security" | "all") =>
  !s || !s.reporting || !s.supported
    ? 0
    : scope === "security"
      ? s.security
      : s.upgradable;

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
