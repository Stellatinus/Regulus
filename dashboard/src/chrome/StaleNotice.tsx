import { useState } from "react";
import { useOldSince } from "../lastData";
import { useConnection } from "../live";
import { formatAgo } from "../format";
import { useT } from "../i18n";
import { Notice } from "../components";

// StaleNotice marks what is on screen as old while the stream to the hub is
// down (#692). A hub that restarts (after an update, for instance) is exactly
// when the administrator is still reading what it just said, so nothing is
// cleared when the connection drops: the page keeps its last data, and this
// line says so until the stream returns and the data is read again. It is not
// shown while the first connection is being made (nothing is old yet).
//
// A page reloaded while the hub is down has no stream to lose, but it shows the
// last answers of the session (lastData.ts, #903): the line says so, and since
// when, until a real answer replaces them.
export function StaleNotice() {
  const t = useT();
  const connection = useConnection();
  const oldSince = useOldSince();
  const [everLive, setEverLive] = useState(false);
  // Set while rendering (React's way to derive state from a changed value).
  if (connection === "live" && !everLive) setEverLive(true);
  if (oldSince !== null && !(everLive && connection !== "live")) {
    return (
      <Notice kind="warn" box>
        <span data-testid="stale-notice">{t("live.restored", { ago: formatAgo(oldSince, undefined, t) })}</span>
      </Notice>
    );
  }
  if (!everLive || connection === "live") return null;
  return (
    <Notice kind="warn" box>
      <span data-testid="stale-notice">{t("live.stale")}</span>
    </Notice>
  );
}
