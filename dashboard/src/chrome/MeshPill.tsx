import { useEffect, useState, type CSSProperties } from "react";
import { useSharedAgents } from "../agents";
import { useConnection } from "../live";
import { useT } from "../i18n";

// How long the live stream may stay down before the indicator turns to the
// error colour (#435). A hub restart takes a few seconds and the dashboard
// reconnects by itself, so a shorter outage is only a warning.
export const LONG_OUTAGE_MS = 60_000;

// The pill of the notch is the connection indicator too: "6/8 Online" while the
// live stream to the hub flows (so the hub is online and the servers are online
// in part), and the warning colour with "Reconnecting…" while it does not. The
// error colour and its own text come only when the stream stayed down for
// LONG_OUTAGE_MS.
export function MeshPill() {
  const t = useT();
  const shared = useSharedAgents();
  const connection = useConnection();
  const [longOutage, setLongOutage] = useState(false);
  const live = connection === "live";
  useEffect(() => {
    if (live) return;
    const timer = setTimeout(() => setLongOutage(true), LONG_OUTAGE_MS);
    return () => {
      clearTimeout(timer);
      setLongOutage(false);
    };
  }, [live]);
  const agents = shared?.state.kind === "ready" ? shared.state.agents : null;
  const online = agents ? agents.filter((a) => a.status === "connected").length : 0;
  let sev = "var(--ok)";
  let text = agents ? t("shell.online", { online, total: agents.length }) : t("live.connected");
  let title = t("shell.meshTitle");
  if (!live) {
    sev = longOutage ? "var(--crit)" : "var(--warn)";
    text = longOutage ? t("live.failed") : connection === "connecting" ? t("live.connecting") : t("live.lost");
    title = t("live.title");
  }
  return (
    // computed: the severity colour comes from the state of the connection
    <a className="mesh-pill" href="#/servers" title={title} role="status" style={{ "--sev": sev } as CSSProperties}>
      <span className="pulse-dot" aria-hidden="true" />
      <span>{text}</span>
    </a>
  );
}
