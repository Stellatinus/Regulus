import type { Agent, AptRun, AptServer, OsReleaseCheck } from "../api";
import { Button, Dot, StatusBadge } from "../components";
import { formatAgo } from "../format";
import { useT } from "../i18n";

// ReleaseCheckState is where the check for a newer release of the distribution
// stands on the card (#911): not asked, running, answered, or failed with the
// reason the hub gave.
export type ReleaseCheckState =
  | { state: "idle" }
  | { state: "checking" }
  | { state: "done"; result: OsReleaseCheck }
  | { state: "error"; message: string };

// SystemCard is the design's "Ubuntu system" card: which system the node runs,
// and whether that system has updates to install (#911).
export function SystemCard({
  agent,
  info,
  run,
  busy,
  release,
  onCheck,
}: {
  agent: Agent;
  info: AptServer | undefined;
  run: AptRun | null;
  busy: boolean;
  release: ReleaseCheckState;
  onCheck: () => void;
}) {
  const t = useT();
  const system = agent.os_version ?? agent.os ?? "";
  const ready = info && info.reporting && info.supported ? info : null;
  const mine = run?.servers.find((s) => s.id === agent.id);
  const checking =
    (run?.kind === "refresh" &&
      run.state === "running" &&
      (mine?.status === "running" || mine?.status === "pending")) ||
    release.state === "checking";
  const rebootRequired = ready?.reboot_required === true;

  let result = "";
  if (!info || !info.reporting) result = t("nodes.updates.system.notReporting");
  else if (!ready) result = t("nodes.updates.system.noApt");
  else if (ready.upgradable > 0)
    result =
      ready.security > 0
        ? t("nodes.updates.system.availableSecurity", { count: ready.upgradable, security: ready.security })
        : t("nodes.updates.system.available", { count: ready.upgradable });
  const checked = ready
    ? ready.refreshed_at
      ? t("updates.lastCheck", { ago: formatAgo(ready.refreshed_at, undefined, t) })
      : t("updates.version.notChecked")
    : "";

  let releaseLine = "";
  let releaseAlert = false;
  if (release.state === "done") {
    const current = release.result.current || agent.os_version || "";
    releaseLine = release.result.newer
      ? t("nodes.updates.system.release.available", { version: release.result.version ?? "?" })
      : t("nodes.updates.system.release.none", { version: current || "?" });
  } else if (release.state === "error") {
    releaseLine = t("nodes.updates.system.release.failed", { reason: release.message });
    releaseAlert = true;
  } else if (ready && !agent.os_release) releaseLine = t("nodes.updates.system.release.notReporting");
  else if (ready && agent.os_release?.supported === false) releaseLine = t("nodes.updates.system.release.noTool");

  return (
    <div className="update-card">
      <div className="update-card-head">
        <div>
          <div className="update-title-row">
            <Dot color="var(--accent-ubuntu)" />
            <span className="update-title">{t("nodes.updates.system.title")}</span>
            {rebootRequired ? <StatusBadge variant="pill" tone="warn">{t("updates.apt.pill.reboot")}</StatusBadge> : <StatusBadge variant="pill" tone="ok">{system || "?"}</StatusBadge>}
          </div>
          {(result || checked) && (
            <p className="update-desc" role="status">
              {[result, checked].filter(Boolean).join(" ")}
            </p>
          )}
          {releaseLine && (
            <p className="update-desc" role={releaseAlert ? "alert" : "status"}>
              {releaseLine}
            </p>
          )}
        </div>
        {ready && (
          <span className="update-card-actions">
            <Button className="update-run-btn ubuntu" busy={checking} disabled={busy} onClick={onCheck}>
              {checking ? t("nodes.updates.system.checking") : t("nodes.updates.system.check")}
            </Button>
          </span>
        )}
      </div>
    </div>
  );
}
