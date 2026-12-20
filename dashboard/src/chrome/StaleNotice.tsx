import { useEffect, useState } from "react";
import { useConnection } from "../live";
import { useT } from "../i18n";
import { isRestoredFromCache, onRestoredFromCache } from "../sessionCache";
import { Notice } from "../components";

// StaleNotice marks what is on screen as old while the stream to the hub is
// down (#692) or after a page reload while the hub is unreachable (#903). A hub
// that restarts (after an update, for instance) is exactly when the
// administrator is still reading what it just said, so nothing is cleared when
// the connection drops: the page keeps its last data, and this line says so
// until the stream returns and the data is read again. It is not shown while
// the first connection is being made (nothing is old yet).
export function StaleNotice() {
  const t = useT();
  const connection = useConnection();
  const [everLive, setEverLive] = useState(false);
  const [restored, setRestored] = useState(() => isRestoredFromCache());
  useEffect(() => onRestoredFromCache(() => setRestored(true)), []);
  // Set while rendering (React's way to derive state from a changed value).
  if (connection === "live" && !everLive) setEverLive(true);
  if ((!everLive && !restored) || connection === "live") return null;
  return (
    <Notice kind="warn" box>
      <span data-testid="stale-notice">{t("live.stale")}</span>
    </Notice>
  );
}
