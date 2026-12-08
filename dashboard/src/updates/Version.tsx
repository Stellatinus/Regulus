import { useState } from "react";
import { type UpdateChannel, type UpdateStatus } from "../api";
import { formatAgo, formatBytes } from "../format";
import { applyMessageText } from "../hubTexts";
import { useT, type MessageKey } from "../i18n";
import { Button, Card, Notice } from "../components";
import { HostCheck } from "./HostCheck";
import { formatIndexDetail } from "./shared";

export function Version({
  status,
  busy,
  onCheck,
  onDownload,
  onApply,
  onRepair,
}: {
  status: UpdateStatus;
  busy: boolean;
  onCheck: () => void;
  onDownload: () => void;
  onApply: (confirmLowerLevel: boolean) => Promise<void>;
  onRepair: (items: string[]) => Promise<void>;
}) {
  const t = useT();
  const { latest, staged, last_apply: last } = status;
  const channelName = (c: UpdateChannel) => t(`updates.channel.${c}`);
  const [confirming, setConfirming] = useState(false);
  // The yes to an update that moves to a less stable level (#487).
  const low = status.lower_level;
  // Units an update from the dashboard left behind (#254).
  const host = status.host;
  // What the Repair button can create (the hub says which, internal/hostsync);
  // the rest of the units, and the units that differ, need install.sh.
  const needsInstaller =
    (host?.differ?.length ?? 0) > 0 ||
    (host?.items ?? []).some((i) => !i.fixable) ||
    (host?.missing ?? []).some(
      (u) => !(host?.items ?? []).some((i) => i.name === u && i.fixable),
    );
  const [lowerOk, setLowerOk] = useState(false);
  const downloaded =
    staged !== null && latest !== null && staged.version === latest.version;
  return (
    <Card as="section" variant="ruled" stack headingId="version-heading" title={t("updates.version.title")}>
      <p>
        {t("updates.version.runs")}{" "}
        <strong>{status.current_version || t("updates.unknown")}</strong>{" "}
        {t("updates.version.platform", { platform: status.platform })}
      </p>
      {!status.release_build && (
        <p className="muted">{t("updates.version.devBuild")}</p>
      )}
      {!status.checks_enabled && (
        <Notice kind="success">
          {t("updates.version.checksOffBefore")}
          <code>updates.check</code>
          {t("updates.version.checksOffAfter")}
        </Notice>
      )}

      {status.checks_enabled && (
        <>
          {status.update_available && latest ? (
            <div role="status" aria-label={t("updates.version.availableLabel")}>
              <p>
                <strong>
                  {t("updates.version.availableVersion", {
                    version: latest.version,
                  })}
                </strong>
                {latest.channel !== "stable" && ` (${latest.channel})`}{" "}
                {t("updates.version.isAvailable")}
                {latest.url.startsWith("https://") && (
                  <>
                    {" "}
                    <a href={latest.url} target="_blank" rel="noreferrer">
                      {t("updates.version.releasePage")}
                    </a>
                  </>
                )}
              </p>
              {latest.notes && <pre className="notes">{latest.notes}</pre>}
            </div>
          ) : (
            status.release_build &&
            latest && (
              <Notice kind="success">
                {t("updates.version.upToDate", {
                  channel: channelName(status.channel),
                  version: latest.version,
                })}
              </Notice>
            )
          )}
          {status.release_build &&
            !latest &&
            status.checked_at &&
            !status.check_error && (
              <Notice kind="success">
                {t("updates.version.noRelease", {
                  channel: channelName(status.channel),
                })}
              </Notice>
            )}
          <p className="muted">
            {status.checked_at
              ? t("updates.version.checked", {
                  ago: formatAgo(status.checked_at, undefined, t),
                })
              : t("updates.version.notChecked")}
          </p>
          {status.check_error && (
            <Notice kind="error">
              {t("updates.version.checkFailed", { error: status.check_error })}
            </Notice>
          )}
          {status.check_error && status.succeeded_at && !status.check_stale && (
            <p className="muted">
              {t("updates.version.lastSuccess", {
                ago: formatAgo(status.succeeded_at, undefined, t),
              })}
            </p>
          )}
          {status.index_problem && (
            <p role="alert" className="note warn">
              {t(`updates.index.${status.index_problem}` as MessageKey, {
                detail:
                  status.index_problem === "invalid"
                    ? (status.index_detail ?? "")
                    : formatIndexDetail(status.index_detail),
              })}
            </p>
          )}
          {status.check_stale && (
            <p role="alert" className="note warn">
              {status.succeeded_at
                ? t("updates.version.stale", {
                    when: new Date(status.succeeded_at).toLocaleString(),
                  })
                : t("updates.version.staleNever")}
            </p>
          )}
        </>
      )}

      {(host || status.host_repair) && (
        <HostCheck
          status={status}
          busy={busy}
          needsInstaller={needsInstaller}
          onRepair={onRepair}
        />
      )}

      {low && (
        <div
          role="alert"
          className="note warn"
          aria-label={t("updates.lower.label")}
        >
          <p>
            <strong>
              {t("updates.lower.warning", {
                fromLevel: channelName(low.from_level),
                fromVersion: low.from_version,
                toLevel: channelName(low.to_level),
                toVersion: low.to_version,
              })}
            </strong>
          </p>
          <p>
            {t("updates.lower.meaning", {
              fromLevel: channelName(low.from_level),
              toLevel: channelName(low.to_level),
            })}{" "}
            {t("updates.lower.back", {
              fromLevel: channelName(low.from_level),
            })}
          </p>
          {status.mode === "automatic" && <p>{t("updates.lower.automatic")}</p>}
        </div>
      )}

      {staged && (
        <div role="status" aria-label={t("updates.staged.label")}>
          <p>
            {t("updates.staged.version")} <strong>{staged.version}</strong>{" "}
            {t("updates.staged.downloaded", {
              size: formatBytes(staged.size),
              archive: staged.archive,
            })}{" "}
            {staged.verified === "signature"
              ? t("updates.staged.signature")
              : t("updates.staged.checksum")}{" "}
            {t("updates.staged.itIs")}{" "}
            <strong>{t("updates.staged.notInstalled")}</strong>
            {status.apply_enabled
              ? t("updates.staged.applyOn")
              : t("updates.staged.applyOff")}
          </p>
          {staged.verified !== "signature" && (
            <p className="muted">{t("updates.staged.checksumNote")}</p>
          )}
        </div>
      )}
      {status.postgres && (
        <p className="muted" data-testid="updates-postgres-note">
          {t("updates.postgres.note")}
        </p>
      )}
      {status.downloading && <Notice kind="success">{t("updates.downloading")}</Notice>}
      {status.applying && (
        <Notice kind="success">
          {t("updates.applying.head", {
            what: staged?.version ?? t("updates.applying.theUpdate"),
          })}{" "}
          {t("updates.applying.rest")}
        </Notice>
      )}
      {status.status_socket && (
        <p role="status" className="muted">
          {t("updates.noStatusSocket")} {status.status_socket}
        </p>
      )}
      {status.trust_fallback && (
        <p role="status" className="muted">
          {t("updates.trustFallback")} {status.trust_fallback}
        </p>
      )}
      {status.apply_stalled && (
        <Notice kind="error">
          {t("updates.stalled")}{" "}
          <code>systemctl enable --now regulus-update.path</code>.
        </Notice>
      )}
      {last && !status.applying && last.outcome === "applied" && (
        <Notice kind="success">
          {last.from
            ? t("updates.last.appliedFrom", {
                version: last.version,
                from: last.from,
                ago: formatAgo(last.at, undefined, t),
              })
            : t("updates.last.applied", {
                version: last.version,
                ago: formatAgo(last.at, undefined, t),
              })}
        </Notice>
      )}
      {last && !status.applying && last.outcome !== "applied" && (
        <Notice kind="error">
          {last.outcome === "rolled_back"
            ? t("updates.last.rolledBack", { version: last.version })
            : t("updates.last.notInstalled", { version: last.version })}
          {last.message ? ` ${applyMessageText(t, last)}` : ""}
        </Notice>
      )}
      {status.download_error && (
        <Notice kind="error">
          {t("updates.downloadFailed", { error: status.download_error })}
        </Notice>
      )}

      <p className="row-actions">
        <Button
          onClick={onCheck}
          disabled={busy || status.checking || !status.checks_enabled}
        >
          {status.checking
            ? t("updates.action.checking")
            : t("updates.action.checkNow")}
        </Button>
        {status.update_available && latest && !downloaded && (
          <Button
            onClick={onDownload}
            disabled={busy || status.downloading}
          >
            {t("updates.action.download", { version: latest.version })}
          </Button>
        )}
        {status.apply_available && staged && !confirming && (
          <Button
            onClick={() => setConfirming(true)}
            disabled={busy}
          >
            {t("updates.action.install", { version: staged.version })}
          </Button>
        )}
      </p>
      {confirming && staged && status.apply_available && (
        <div role="group" aria-label={t("updates.confirm.label")}>
          <p>{t("updates.confirm.text", { version: staged.version })}</p>
          {low && (
            <label className="choice">
              <input
                type="checkbox"
                checked={lowerOk}
                onChange={(e) => setLowerOk(e.target.checked)}
              />
              {t("updates.lower.confirm", {
                toLevel: channelName(low.to_level),
              })}
            </label>
          )}
          <p className="row-actions">
            <Button
              disabled={busy || (low !== undefined && !lowerOk)}
              onClick={() => {
                setConfirming(false);
                const confirmed = low !== undefined && lowerOk;
                setLowerOk(false);
                void onApply(confirmed);
              }}
            >
              {t("updates.action.installNow")}
            </Button>
            <Button
              onClick={() => {
                setConfirming(false);
                setLowerOk(false);
              }}
            >
              {t("updates.action.cancel")}
            </Button>
          </p>
        </div>
      )}
    </Card>
  );
}
