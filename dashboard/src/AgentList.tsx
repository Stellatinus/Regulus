import { useEffect, useState, type ReactNode } from "react";
import { ApiError, fetchAgents, type Agent } from "./api";
import { serverHref } from "./route";
import { formatAgo, formatDuration } from "./format";
import { useSession } from "./session";
import { clearSessionCache, isUnreachableError, markRestoredFromCache, readSessionCache, writeSessionCache } from "./sessionCache";
import { useT, type MessageKey } from "./i18n";
import type { Translator } from "./widgets/registry";
import { isLimited } from "./limits";
import { nodeTypeDef, useNodeTypes } from "./nodeTypes";
import { Notice, StatusBadge, Table, Text, Row } from "./components";

const REFRESH_MS = 5000;

type State =
  | { kind: "loading" }
  | { kind: "error"; message: string }
  | { kind: "ready"; agents: Agent[] };

interface Props {
  refreshMs?: number;
  // Show the "Servers" heading; a widget has its own title.
  heading?: boolean;
  // Called when the hub answers 401: the session has ended.
  onUnauthorized?: () => void;
  // List every enrolled server, also those that are offline or revoked.
  all?: boolean;
  // Called after the list changes; the page uses it to refresh when an agent is
  // added, renamed or revoked.
  reloadKey?: number;
  // Shown at the far right of the title row (the Servers page puts its "+"
  // button there, #428).
  actions?: ReactNode;
  // Shown between the title row and the list (the open "Add a server" panel).
  belowTitle?: ReactNode;
}

export function AgentList({ refreshMs = REFRESH_MS, heading = true, onUnauthorized: onUnauthorizedProp, all = false, reloadKey = 0, actions, belowTitle }: Props) {
  const t = useT();
  const session = useSession();
  const onUnauthorized = onUnauthorizedProp ?? session?.expired;
  const [state, setState] = useState<State>({ kind: "loading" });

  useEffect(() => {
    const controller = new AbortController();
    const cacheKey = all ? "agents.all" : "agents.connected";
    const load = () => {
      fetchAgents(controller.signal, all).then(
        (agents) => {
          writeSessionCache(cacheKey, agents);
          setState({ kind: "ready", agents });
        },
        (err: unknown) => {
          if (controller.signal.aborted) return;
          if (err instanceof ApiError && err.status === 401) {
            clearSessionCache();
            onUnauthorized?.();
            return;
          }
          // The list already shown stays (the notice of the shell says it is old); on reload while down, restore from sessionStorage (#692, #903).
          setState((prev) => {
            if (prev.kind === "ready") return prev;
            if (isUnreachableError(err)) {
              const cached = readSessionCache<Agent[]>(cacheKey);
              if (cached) {
                markRestoredFromCache();
                return { kind: "ready", agents: cached };
              }
            }
            return { kind: "error", message: err instanceof Error ? err.message : String(err) };
          });
        },
      );
    };
    load();
    const timer = setInterval(load, refreshMs);
    return () => {
      controller.abort();
      clearInterval(timer);
    };
  }, [refreshMs, onUnauthorized, all, reloadKey]);

  return (
    <section aria-labelledby="agents-heading">
      {heading ? (
        <div className="page-title">
          <Text as="h2" id="agents-heading" flush>{t("servers.list.heading")}</Text>
          {state.kind === "ready" && <StatusCounts agents={state.agents} />}
          {actions && <span className="title-actions">{actions}</span>}
        </div>
      ) : (
        <h2 id="agents-heading" className="visually-hidden">{t("servers.list.heading")}</h2>
      )}
      {belowTitle}
      {state.kind === "loading" && <p>{t("servers.loading")}</p>}
      {state.kind === "error" && <Notice kind="error">{t("servers.list.loadError", { message: state.message })}</Notice>}
      {state.kind === "ready" && state.agents.length === 0 && <p>{all ? t("servers.list.noServers") : t("servers.list.noneConnected")}</p>}
      {state.kind === "ready" && state.agents.length > 0 && <AgentTable agents={state.agents} counts={!heading} />}
    </section>
  );
}

// displayName is what to call a server: the name an admin gave it, else its
// host name, else its id.
export const displayName = (a: Agent) => a.name || a.hostname || a.id;

const STATUS_LABEL: Record<Agent["status"], MessageKey> = {
  connected: "servers.status.online",
  stale: "servers.status.stale",
  offline: "servers.status.offline",
  revoked: "servers.status.revoked",
  incompatible: "servers.status.incompatible",
};

// versionNote says, in a few words, what to do about an agent whose release
// differs from the hub's, or "" when there is nothing to do.
export function versionNote(a: Agent, t: Translator): string {
  if (a.status === "incompatible") return t("servers.list.noteTooOld");
  if (a.update_only) return t("servers.list.noteUpdateOnly");
  if (a.compatibility === "behind") return t("servers.list.noteBehind");
  if (a.compatibility === "ahead") return t("servers.list.noteAhead");
  return "";
}

// A node that runs an older Regulus than the hub (or one so old that it is
// connected only to be updated) has an update to make.
export const needsUpdate = (a: Agent) => a.compatibility === "behind" || a.compatibility === "too_old" || a.update_only === true;

// powerStateHint says why a power state that needs a reason is shown.
export function powerStateHint(a: Agent, t: (k: MessageKey) => string): string | undefined {
  if (a.power_state === "restart_timeout") return t("nodes.power.timeoutReason");
  if (a.power_state === "wake_timeout") return t("nodes.power.wakeTimeoutReason");
  if (a.power_state === "connecting_failed" && a.power_reason) return t(`nodes.power.failure.${a.power_reason}` as MessageKey);
  return undefined;
}

// A stop somebody asked for (#705) replaces the plain status: "Restarting" or
// "Off" says more than "Offline" for a node that was meant to go away.
export const statusLabel = (a: Agent, t: Translator) =>
  a.power_state ? t(`nodes.power.state.${a.power_state}` as MessageKey) : t(STATUS_LABEL[a.status]);

// agentRole is the node role of a server. A hub older than 0.3.0-alpha.2 does
// not send it: the built-in agent ("local") is then the hub, the rest agents.
export const agentRole = (a: Agent) => a.role ?? (a.id === "local" ? "hub" : "agent");

// roleLabel is the word for the role; a role the dashboard does not know is
// shown as the hub names it.
export function roleLabel(a: Agent, t: Translator): string {
  const role = agentRole(a);
  if (role === "hub") return t("servers.role.hub");
  if (role === "agent") return t("servers.role.agent");
  return role;
}

// lastContact says when the hub last heard from a server.
export function lastContact(a: Agent, t: Translator): string {
  if (a.status === "connected" || a.status === "stale") return formatAgo(a.last_heartbeat, undefined, t);
  return a.last_seen_at ? formatAgo(a.last_seen_at, undefined, t) : t("servers.list.neverConnected");
}

// StatusCounts says how many servers are in each state ("3 online, 1 offline").
function StatusCounts({ agents }: { agents: Agent[] }) {
  const t = useT();
  const order: Agent["status"][] = ["connected", "stale", "offline", "incompatible", "revoked"];
  const counts = order.map((s) => [s, agents.filter((a) => a.status === s).length] as const).filter(([, n]) => n > 0);
  if (agents.length < 2) return null;
  return (
    <Row actions as="span" aria-label={t("servers.list.counts")}>
      {counts.map(([s, n]) => (
        <StatusBadge state={s}>
          {n} {t(STATUS_LABEL[s])}
        </StatusBadge>
      ))}
    </Row>
  );
}

function AgentTable({ agents, counts }: { agents: Agent[]; counts: boolean }) {
  const t = useT();
  const typeOf = useNodeTypes();
  return (
    <>
    {counts && <StatusCounts agents={agents} />}
    <Table
      rows={agents}
      rowKey={(a) => a.id}
      columns={[
        {
          key: "node",
          header: t("servers.list.node"),
          render: (a) => (
            <span>
              <a href={serverHref(a.id)} className="mono">
                {displayName(a)}
              </a>
              {a.name && a.hostname && a.name !== a.hostname ? <Text tone="muted"> {a.hostname}</Text> : null}
            </span>
          ),
        },
        {
          key: "nodeType",
          header: t("servers.list.nodeType"),
          // The type the person chose, as the Nodes page shows it; the role stays in the node window (#494).
          render: (a) => <span className={agentRole(a) === "hub" ? "status hub" : "muted"}>{t(nodeTypeDef(typeOf(a)).label)}</span>,
        },
        { key: "system", header: t("servers.fact.system"), render: (a) => [a.os_version ?? a.os, a.arch].filter(Boolean).join(" ") || "-" },
        {
          key: "version",
          header: t("servers.list.version"),
          render: (a) => (
            <span>
              <Text mono>{a.version || "-"}</Text>
              {versionNote(a, t) && <Text tone="muted"> {versionNote(a, t)}</Text>}
            </span>
          ),
        },
        {
          key: "status",
          header: t("servers.fact.status"),
          render: (a) => (
            <span>
              <StatusBadge state={a.status}>{statusLabel(a, t)}</StatusBadge>
              {isLimited(a) && <Text tone="muted"> {t("servers.metrics.limited")}</Text>}
            </span>
          ),
        },
        { key: "lastContact", header: t("servers.fact.lastContact"), render: (a) => lastContact(a, t) },
        { key: "uptime", header: t("servers.fact.uptime"), render: (a) => (a.uptime_seconds === null ? "-" : formatDuration(a.uptime_seconds, t)) },
      ]}
    />
    </>
  );
}
