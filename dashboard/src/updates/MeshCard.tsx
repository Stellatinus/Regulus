import { type RolloutStatus, type UpdateStatus } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Button } from "../components";
import { ServerRow } from "./rows";

export function MeshCard({
  row,
  status,
  rollout,
  busy,
  lowerOk,
  onLowerOk,
  onUpdate,
}: {
  row: ServerRow;
  status: UpdateStatus;
  rollout: RolloutStatus | null;
  busy: boolean;
  lowerOk: boolean;
  onLowerOk: (v: boolean) => void;
  onUpdate: (lowers: boolean) => void;
}) {
  const t = useT();
  const channel = (c: string) => t(`updates.channel.${c}` as MessageKey);
  let pill: React.ReactNode;
  let desc: string;
  let button: React.ReactNode = null;
  let lowers: { level: string } | null = null;

  if (row.isHub) {
    const latest = status.latest;
    const available = status.update_available && latest !== null;
    const cur = status.current_version || row.version;
    pill = available ? (
      <span className="upd-pill mesh">{`${cur} → ${latest.version}`}</span>
    ) : (
      <span className="upd-pill ok mono">{cur}</span>
    );
    desc = available
      ? t("updates.mesh.hubAvailable", { version: latest.version })
      : t("updates.mesh.hubCurrent", { version: cur });
    if (available) {
      button = (
        <Button
          className="update-run-btn mesh"
          onClick={() =>
            document
              .getElementById("version-heading")
              ?.scrollIntoView?.({ behavior: "smooth", block: "start" })
          }
        >
          {t("updates.mesh.update")}
        </Button>
      );
    }
  } else {
    const cand = rollout?.candidates.find((c) => c.id === row.id);
    const mine = rollout?.agents.find((a) => a.id === row.id);
    const updating =
      rollout?.state === "running" &&
      mine !== undefined &&
      (mine.status === "offered" ||
        mine.status === "installing" ||
        mine.status === "pending");
    if (cand && rollout) {
      pill = (
        <span className="upd-pill mesh">{`${cand.from} → ${rollout.target}`}</span>
      );
      desc = t("updates.mesh.agentBehind", { target: rollout.target });
      if (cand.lowers_level) {
        lowers = { level: channel(rollout.target_level ?? "stable") };
      }
      button = (
        <Button
          className="update-run-btn mesh"
          disabled={
            busy || !row.online || updating || (lowers !== null && !lowerOk)
          }
          onClick={() => onUpdate(lowers !== null && lowerOk)}
        >
          {updating ? t("updates.mesh.updating") : t("updates.mesh.update")}
        </Button>
      );
    } else {
      pill = (
        <span className="upd-pill ok mono">{row.version || "?"}</span>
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
      {lowers && (
        <div className="note warn">
          <p>{t("updates.mesh.lowers", { level: lowers.level })}</p>
          <label className="choice">
            <input
              type="checkbox"
              checked={lowerOk}
              onChange={(e) => onLowerOk(e.target.checked)}
            />
            {t("updates.mesh.lowersConfirm", {
              name: row.name,
              level: lowers.level,
            })}
          </label>
        </div>
      )}
    </div>
  );
}
