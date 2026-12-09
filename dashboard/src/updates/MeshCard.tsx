import { useState } from "react";
import { type RolloutStatus, type UpdateStatus } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Button, StatusBadge } from "../components";
import { ApplyConfirm } from "./ApplyConfirm";
import { formatAgo } from "../format";
import { ServerRow } from "./rows";

export function MeshCard({
  row,
  status,
  rollout,
  busy,
  onUpdate,
  onHubUpdate,
}: {
  row: ServerRow;
  // What the button of the hub's own server does; the default scrolls to the
  // version card of the page it is on.
  onHubUpdate?: () => void;
  status: UpdateStatus;
  rollout: RolloutStatus | null;
  busy: boolean;
  // Called once the dialog is confirmed; the yes to a move to a less stable
  // level is asked in the dialog (#693).
  onUpdate: (lowers: boolean) => void;
}) {
  const t = useT();
  const channel = (c: string) => t(`updates.channel.${c}` as MessageKey);
  const [confirming, setConfirming] = useState(false);
  let pill: React.ReactNode;
  let desc: string;
  let button: React.ReactNode = null;
  let lowers: { level: string } | null = null;
  let target: string | null = null;
  let mixed = false;

  if (row.isHub) {
    const latest = status.latest;
    const available = status.update_available && latest !== null;
    const cur = status.current_version || row.version;
    pill = available ? (
      <StatusBadge variant="pill" tone="mesh">{`${cur} → ${latest.version}`}</StatusBadge>
    ) : (
      <StatusBadge variant="pill" tone="ok">{cur}</StatusBadge>
    );
    desc = available
      ? t("updates.mesh.hubAvailable", { version: latest.version })
      : t("updates.mesh.hubCurrent", { version: cur });
    if (available) {
      button = (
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
      button = (
        <Button
          className="update-run-btn mesh"
          disabled={busy || !row.online || updating || hubFirst}
          onClick={() => setConfirming(true)}
        >
          {updating ? t("updates.mesh.updating") : t("updates.mesh.update")}
        </Button>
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
        desc = t("updates.mesh.agentCurrent");
      } else {
        pill = <StatusBadge variant="pill" tone="warn">{row.version}</StatusBadge>;
        desc = t("updates.mesh.agentMixed", { version: row.version, target: hubVersion });
        mixed = true;
      }
    }
  }
  return (
    <div className="update-card">
      <div className="update-card-head">
        <div>
          <div className="update-title-row">
            <span className="dot-indicator" style={{ background: "#8b5cf6" }} />
            <span className="update-title">{t("updates.mesh.title")}</span>
            {pill}
          </div>
          <p className="update-desc">
            {desc}
            {!row.isHub && row.reportedAt && ` ${t("updates.mesh.reported", { ago: formatAgo(row.reportedAt, undefined, t) })}`}
          </p>
        </div>
        {button}
      </div>
      {mixed && (
        <p role="status" className="note warn">
          {t("updates.mesh.mixed")}
        </p>
      )}
      {!row.isHub && <MeshProgress agentId={row.id} rollout={rollout} reportedVersion={row.version} />}
      {lowers && (
        <div className="note warn">
          <p>{t("updates.mesh.lowers", { level: lowers.level })}</p>
        </div>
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
export function MeshProgress({ agentId, rollout, reportedVersion }: { agentId: string; rollout: RolloutStatus | null; reportedVersion?: string }) {
  const t = useT();
  const mine = (Array.isArray(rollout?.agents) ? rollout.agents : []).find((a) => a.id === agentId);
  const pct = mine ? MESH_PHASE[mine.status] : undefined;
  // The last rollout stays on the hub; show it while it runs, and when it
  // ended within five minutes before this page was opened or after, not for ever.
  const [opened] = useState(() => Date.now());
  const recent =
    rollout?.state === "running" ||
    (rollout?.finished_at != null && Date.parse(rollout.finished_at) >= opened - 5 * 60 * 1000);
  if (!mine || pct === undefined || !recent) return null;
  if (rollout?.state !== "running" && mine.status === "updated" && reportedVersion !== undefined && reportedVersion !== rollout?.target) return null;
  const failed = mine.status === "failed";
  return (
    <div className="update-progress-box" role="status" aria-label={t("updates.mesh.progress")}>
      <div className="update-progress-meta">
        <span>{t(`updates.agent.${mine.status}` as MessageKey)}</span>
        <span className="mono">{pct}%</span>
      </div>
      <div
        className={`progress-track${failed ? " failed" : ""}`}
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={pct}
      >
        <div className="progress-fill" style={{ width: `${pct}%`, background: "var(--accent-mesh)" }} />
      </div>
      {failed && mine.message && <p className="update-desc">{mine.message}</p>}
    </div>
  );
}
