import { useEffect, useState } from "react";
import { type RolloutStatus, type UpdateStatus } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Button, StatusBadge, Text, Notice, Dot } from "../components";
import { ApplyConfirm } from "./ApplyConfirm";
import { formatAgo } from "../format";
import { ServerRow } from "./rows";

// Over 300 lines on purpose: the card and its progress bar share the table of the
// rollout's phases.

// MeshCard is the one card of Regulus Mesh. In the node window it is also the
// card of the hub's own release (#912): the release was a second card with its
// own Check now, Download and Install, and it was a duplicate. The hub looks
// for, downloads and installs a release, so the node window hands it the three
// actions and the card shows them in the three states of the design:
//
//   no update            Check now
//   update available     Download and install | Download update
//   update downloaded    Install update | Check now
//
// The Settings page keeps the card without those actions (onCheck is absent) and
// its own release card, until #883.
export function MeshCard({
  row,
  status,
  rollout,
  busy,
  onUpdate,
  onHubUpdate,
  onCheck,
  onDownloadUpdate,
  onInstallUpdate,
  onDownloadAndInstall,
}: {
  row: ServerRow;
  // What the button of the hub's own server does on the Settings page; the
  // default scrolls to the version card of the page it is on.
  onHubUpdate?: () => void;
  status: UpdateStatus;
  rollout: RolloutStatus | null;
  busy: boolean;
  // Called once the dialog is confirmed; the yes to a move to a less stable
  // level is asked in the dialog (#693).
  onUpdate: (lowers: boolean) => void;
  // The release actions of the node window (#912). Absent on the Settings page.
  onCheck?: () => void;
  onDownloadUpdate?: () => void;
  onInstallUpdate?: (lowerOk: boolean) => void;
  onDownloadAndInstall?: (lowerOk: boolean) => void;
}) {
  const t = useT();
  const channel = (c: string) => t(`updates.channel.${c}` as MessageKey);
  const [confirming, setConfirming] = useState(false);
  // "install" is Install update, "both" is Download and install: both install,
  // so both ask the confirmation of ApplyConfirm.
  const [confirmInstall, setConfirmInstall] = useState<"install" | "both" | null>(null);
  let pill: React.ReactNode;
  let desc: string;
  let actions: React.ReactNode = null;
  let lowers: { level: string } | null = null;
  let target: string | null = null;
  let mixed = false;
  // What the hub's card says under the head when there is nothing to press.
  let note: React.ReactNode = null;
  // The confirmation of the hub's release, which is not the one of a server
  // (that one uses lowers and target, as the Settings page has them).
  let hubDialog: React.ReactNode = null;

  const release = onCheck !== undefined && onDownloadUpdate !== undefined && onInstallUpdate !== undefined && onDownloadAndInstall !== undefined;
  const releaseWorking = busy || status.checking || status.downloading || status.applying;

  if (row.isHub) {
    const latest = status.latest;
    const available = status.update_available && latest !== null;
    const cur = status.current_version || row.version;
    const downloaded = available && latest !== null && status.staged?.version === latest.version;
    pill = available ? (
      <StatusBadge variant="pill" tone="mesh">{`${cur} → ${latest.version}`}</StatusBadge>
    ) : (
      <StatusBadge variant="pill" tone="ok">{cur}</StatusBadge>
    );
    // Nothing below the title when there is nothing to say: the version beside
    // the title already says which one the hub runs (#914).
    desc = available
      ? downloaded
        ? t("nodes.updates.mesh.downloaded", { version: latest.version })
        : t("updates.mesh.hubAvailable", { version: latest.version })
      : "";
    if (release) {
      const lowLabel = status.lower_level
        ? t("updates.lower.confirm", { toLevel: channel(status.lower_level.to_level) })
        : undefined;
      actions = (
        <span className="update-card-actions">
          {available && (
            <Button
              className="update-run-btn mesh"
              variant="action"
              disabled={releaseWorking}
              onClick={() => setConfirmInstall(downloaded ? "install" : "both")}
            >
              {downloaded
                ? t("nodes.updates.mesh.install", { version: latest.version })
                : t("nodes.updates.mesh.downloadInstall")}
            </Button>
          )}
          {available && !downloaded && (
            <Button className="update-run-btn mesh" disabled={releaseWorking} onClick={onDownloadUpdate}>
              {t("nodes.updates.mesh.download")}
            </Button>
          )}
          {status.checks_enabled && (
            <Button variant="action" busy={status.checking} disabled={releaseWorking} onClick={onCheck}>
              {status.checking ? t("updates.action.checking") : t("updates.action.checkNow")}
            </Button>
          )}
        </span>
      );
      if (!status.checks_enabled) note = <p className="update-desc">{t("nodes.updates.mesh.checksOff")}</p>;
      if (status.check_error) {
        note = <p role="alert" className="update-desc">{t("updates.version.checkFailed", { error: status.check_error })}</p>;
      }
      if (status.download_error) {
        note = <p role="alert" className="update-desc">{t("updates.downloadFailed", { error: status.download_error })}</p>;
      }
      if (confirmInstall !== null) {
        const version = latest?.version ?? "";
        const how = confirmInstall;
        hubDialog = (
          <ApplyConfirm
            title={t("updates.confirm.title", { version })}
            text={t("updates.confirm.text", { version })}
            lowerLabel={lowLabel}
            busy={releaseWorking}
            onConfirm={(lowerOk) => {
              setConfirmInstall(null);
              if (how === "both") onDownloadAndInstall(lowerOk);
              else onInstallUpdate(lowerOk);
            }}
            onCancel={() => setConfirmInstall(null)}
          />
        );
      }
    } else if (available) {
      actions = (
        <Button
          className="update-run-btn mesh"
          onClick={
            onHubUpdate ??
            (() =>
              document
                .getElementById("version-heading")
                ?.scrollIntoView?.({ behavior: "smooth", block: "start" }))
          }
        >
          {t("updates.mesh.update")}
        </Button>
      );
    } else if (onCheck !== undefined && status.checks_enabled) {
      actions = (
        <Button variant="action" busy={status.checking} disabled={releaseWorking} onClick={onCheck}>
          {status.checking ? t("updates.action.checking") : t("updates.action.checkNow")}
        </Button>
      );
    }
  } else {
    const cand = (rollout?.candidates ?? []).find((c) => c.id === row.id);
    const mine = (rollout?.agents ?? []).find((a) => a.id === row.id);
    const updating =
      rollout?.state === "running" &&
      mine !== undefined &&
      (mine.status === "offered" ||
        mine.status === "installing" ||
        mine.status === "pending");
    if (cand && rollout) {
      // The hub is updated first, then the servers (#823): the hub refuses a
      // rollout meanwhile, and the card says so instead of offering it.
      const hubFirst = rollout.hub_updating === true;
      pill = (
        <StatusBadge variant="pill" tone="mesh">{`${cand.from} → ${rollout.target}`}</StatusBadge>
      );
      desc = hubFirst
        ? t("updates.mesh.hubFirst")
        : t("updates.mesh.agentBehind", { target: rollout.target });
      target = rollout.target;
      mixed = true;
      if (cand.lowers_level) {
        lowers = { level: channel(rollout.target_level ?? "stable") };
      }
      actions = (
        <span className="update-card-actions">
          <Button
            className="update-run-btn mesh"
            disabled={busy || !row.online || updating || hubFirst}
            onClick={() => setConfirming(true)}
          >
            {updating ? t("updates.mesh.updating") : t("updates.mesh.update")}
          </Button>
          {/* #913: nothing can be asked of a node that is offline. */}
          {onCheck !== undefined && row.online && (
            <Button disabled={busy} onClick={onCheck}>
              {t("updates.action.checkNow")}
            </Button>
          )}
        </span>
      );
    } else {
      // What the server itself reported, never the target: a server that has
      // not reported is unknown, and one on another version than the hub is a
      // mixed pair, however the page got here (#695).
      const hubVersion = rollout?.target || status.current_version;
      if (!row.version) {
        pill = <StatusBadge variant="pill" tone="neutral">{t("updates.unknown")}</StatusBadge>;
        desc = t("updates.mesh.agentUnknown");
      } else if (row.version === hubVersion) {
        pill = <StatusBadge variant="pill" tone="ok">{row.version}</StatusBadge>;
        desc = "";
      } else {
        pill = <StatusBadge variant="pill" tone="warn">{row.version}</StatusBadge>;
        desc = t("updates.mesh.agentMixed", { version: row.version, target: hubVersion });
        mixed = true;
      }
      if (onCheck !== undefined && row.online) {
        actions = (
          <Button disabled={busy} onClick={onCheck}>
            {t("updates.action.checkNow")}
          </Button>
        );
      }
    }
  }
  // The one line the three cards of a node show: when the version beside the
  // title was last read, and nothing else (#914).
  const checkedAt = row.isHub ? status.checked_at : row.reportedAt;
  const checked = checkedAt ? t("updates.lastCheck", { ago: formatAgo(checkedAt, undefined, t) }) : "";
  return (
    <div className="update-card">
      <div className="update-card-head">
        <div>
          <div className="update-title-row">
            <Dot color="#8b5cf6" />
            <span className="update-title">{t("updates.mesh.title")}</span>
            {pill}
          </div>
          {(desc || checked) && (
            <p className="update-desc">
              {[desc, checked].filter(Boolean).join(" ")}
            </p>
          )}
        </div>
        {actions}
      </div>
      {note}
      {hubDialog}
      {mixed && (
        <Notice kind="warn" look="note">
          {t("updates.mesh.mixed")}
        </Notice>
      )}
      {!row.isHub && <MeshProgress agentId={row.id} rollout={rollout} reportedVersion={row.version} />}
      {lowers && (
        <Notice kind="warn" look="note" role="none" as="div">
          <p>{t("updates.mesh.lowers", { level: lowers.level })}</p>
        </Notice>
      )}
      {confirming && target !== null && (
        <ApplyConfirm
          title={t("updates.mesh.confirmTitle", { name: row.name, target })}
          text={t("updates.mesh.confirmText", { name: row.name, target })}
          lowerLabel={lowers ? t("updates.mesh.lowersConfirm", { name: row.name, level: lowers.level }) : undefined}
          busy={busy}
          onConfirm={(lowerOk) => {
            setConfirming(false);
            onUpdate(lowerOk);
          }}
          onCancel={() => setConfirming(false)}
        />
      )}
    </div>
  );
}

// How far along a server is, by the phases the hub knows (#451, docs/updates.md):
// waiting for its turn, fetching the release from the hub, installing and
// waiting for it to come back, then done. The bar says which phase, not a
// percentage the hub measured.
export const MESH_PHASE: Record<string, number> = { pending: 12, offered: 40, installing: 72, updated: 100, failed: 100 };

// MeshProgress is the bar under the Regulus Mesh card of a server while the
// rollout works on it, and its result after (V4 .update-progress-box).
//
// The last rollout stays on the hub, and it may have been to an older target, so
// "updated" is shown only when the version the server reports is the one the
// hub runs now (#695): the state shown is the reported one, not the recorded one.
// The last rollout stays on the hub; show it while it runs, and briefly after
// it ends, then dismiss it cleanly instead of staying stuck at 100% (#958).
const MESH_DONE_GRACE_MS = 30 * 1000;

export function MeshProgress({ agentId, rollout, reportedVersion }: { agentId: string; rollout: RolloutStatus | null; reportedVersion?: string }) {
  const t = useT();
  const mine = (Array.isArray(rollout?.agents) ? rollout.agents : []).find((a) => a.id === agentId);
  const pct = mine ? MESH_PHASE[mine.status] : undefined;
  const finishedAt = rollout?.finished_at != null ? Date.parse(rollout.finished_at) : NaN;
  const [now, setNow] = useState(() => Date.now());
  const running = rollout?.state === "running";
  useEffect(() => {
    if (running || Number.isNaN(finishedAt)) return;
    const remaining = finishedAt + MESH_DONE_GRACE_MS - Date.now();
    if (remaining <= 0) return;
    const id = window.setTimeout(() => setNow(Date.now()), remaining);
    return () => window.clearTimeout(id);
  }, [running, finishedAt]);
  const recent = running || (!Number.isNaN(finishedAt) && finishedAt + MESH_DONE_GRACE_MS > now);
  if (!mine || pct === undefined || !recent) return null;
  if (!running && mine.status === "updated" && reportedVersion !== undefined && reportedVersion !== rollout?.target) return null;
  const failed = mine.status === "failed";
  return (
    <div className="update-progress-box" role="status" aria-label={t("updates.mesh.progress")}>
      <div className="update-progress-meta">
        <span>{t(`updates.agent.${mine.status}` as MessageKey)}</span>
        <Text mono>{pct}%</Text>
      </div>
      <div
        className={`progress-track${failed ? " failed" : ""}`}
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={pct}
      >
        {/* The width is the computed percent. */}
        <div className="progress-fill" style={{ width: `${pct}%`, background: "var(--accent-mesh)" }} />
      </div>
      {failed && mine.message && <p className="update-desc">{mine.message}</p>}
    </div>
  );
}
