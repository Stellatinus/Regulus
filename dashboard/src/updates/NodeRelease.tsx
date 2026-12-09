import { useState } from "react";
import { type UpdateStatus } from "../api";
import { formatAgo } from "../format";
import { useT } from "../i18n";
import { Button, Notice, StatusBadge } from "../components";
import { ApplyConfirm } from "./ApplyConfirm";
import type { ServerRow } from "./rows";

// NodeRelease is the "Check now" of the Regulus release, in the Updates hub of
// a node (the settings page keeps its own until the per-server list moves to
// Nodes). The hub is the one that looks for, downloads and installs a release,
// so the button asks the hub whatever node you are on; the download and install
// buttons show on the hub's own node, and the other nodes say the hub comes
// first (they follow it, as Regulus Mesh does). Same hub calls as the page of
// Settings: no new backend.
export function NodeRelease({
  status,
  row,
  busy,
  onCheck,
  onDownload,
  onApply,
}: {
  status: UpdateStatus;
  row: ServerRow;
  busy: boolean;
  onCheck: () => void;
  onDownload: () => void;
  onApply: (confirmLowerLevel: boolean) => void;
}) {
  const t = useT();
  const { latest, staged } = status;
  const available = status.update_available && latest !== null;
  const downloaded = available && staged !== null && staged.version === latest.version;
  const low = status.lower_level;
  const [confirming, setConfirming] = useState(false);
  const working = busy || status.checking || status.downloading || status.applying;
  const level = (c: string) => t(`updates.channel.${c}` as "updates.channel.stable");

  return (
    <div className="update-card" role="group" aria-label={t("nodes.updates.release.title")}>
      <div className="update-card-head">
        <div>
          <div className="update-title-row">
            <span className="dot-indicator" style={{ background: "var(--accent-mesh)" }} />
            <span className="update-title">{t("nodes.updates.release.title")}</span>
            {available && latest && <StatusBadge variant="pill" tone="mesh">{latest.version}</StatusBadge>}
          </div>
          <p className="update-desc">{t("nodes.updates.release.desc")}</p>
        </div>
        <span className="update-card-actions">
          <Button variant="action" busy={status.checking || busy} disabled={!status.checks_enabled || working} onClick={onCheck}>
            {status.checking ? t("updates.action.checking") : t("updates.action.checkNow")}
          </Button>
        </span>
      </div>
      {!status.checks_enabled && <p className="update-desc">{t("nodes.updates.release.checksOff")}</p>}
      {status.checks_enabled && (
        <p className="update-desc">
          {available && latest
            ? row.isHub
              ? downloaded
                ? t("nodes.updates.release.downloaded", { version: latest.version })
                : t("nodes.updates.release.available", { version: latest.version })
              : t("nodes.updates.release.hubFirst", { version: latest.version })
            : t("nodes.updates.release.upToDate", { version: status.current_version || "?" })}
          {status.checked_at && ` ${t("updates.version.checked", { ago: formatAgo(status.checked_at, undefined, t) })}`}
        </p>
      )}
      {status.check_error && <Notice kind="error">{t("updates.version.checkFailed", { error: status.check_error })}</Notice>}
      {status.download_error && <Notice kind="error">{t("updates.downloadFailed", { error: status.download_error })}</Notice>}
      {(status.downloading || status.applying) && <Notice kind="success">{t("nodes.updates.release.working")}</Notice>}
      {row.isHub && available && latest && (
        <p className="row-actions">
          {!downloaded && (
            <Button variant="action" disabled={working} onClick={onDownload}>
              {t("updates.action.download", { version: latest.version })}
            </Button>
          )}
          {downloaded && status.apply_available && staged && (
            <Button variant="action" disabled={working} onClick={() => setConfirming(true)}>
              {t("updates.action.install", { version: staged.version })}
            </Button>
          )}
        </p>
      )}
      {confirming && staged && status.apply_available && (
        <ApplyConfirm
          title={t("updates.confirm.title", { version: staged.version })}
          text={t("updates.confirm.text", { version: staged.version })}
          lowerLabel={low ? t("updates.lower.confirm", { toLevel: level(low.to_level) }) : undefined}
          busy={working}
          onConfirm={(lowerOk) => {
            setConfirming(false);
            onApply(lowerOk);
          }}
          onCancel={() => setConfirming(false)}
        />
      )}
    </div>
  );
}
