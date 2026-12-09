import { useState } from "react";
import { type RolloutStatus, type UpdateStatus } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Button, StatusBadge } from "../components";
import { ApplyConfirm } from "./ApplyConfirm";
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
      pill = (
        <StatusBadge variant="pill" tone="mesh">{`${cand.from} → ${rollout.target}`}</StatusBadge>
      );
      desc = t("updates.mesh.agentBehind", { target: rollout.target });
      target = rollout.target;
      if (cand.lowers_level) {
        lowers = { level: channel(rollout.target_level ?? "stable") };
      }
      button = (
        <Button
          className="update-run-btn mesh"
          disabled={busy || !row.online || updating}
          onClick={() => setConfirming(true)}
        >
          {updating ? t("updates.mesh.updating") : t("updates.mesh.update")}
        </Button>
      );
    } else {
      pill = (
        <StatusBadge variant="pill" tone="ok">{row.version || "?"}</StatusBadge>
      );
      desc =
        rollout && row.version === rollout.target
          ? t("updates.mesh.agentCurrent")
          : t("updates.mesh.agentOther", { version: row.version || "?" });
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
          <p className="update-desc">{desc}</p>
        </div>
        {button}
      </div>
      {!row.isHub && <MeshProgress agentId={row.id} rollout={rollout} />}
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
const MESH_PHASE: Record<string, number> = { pending: 12, offered: 40, installing: 72, updated: 100, failed: 100 };

// MeshProgress is the bar under the Regulus Mesh card of a server while the
// rollout works on it, and its result after (V4 .update-progress-box).
export function MeshProgress({ agentId, rollout }: { agentId: string; rollout: RolloutStatus | null }) {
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
