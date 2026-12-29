import { type UpdateChannel, type UpdateStatus } from "../api";
import { formatAgo, formatBytes } from "../format";
import { applyMessageText } from "../hubTexts";
import { useT, type MessageKey } from "../i18n";
import { Button, Card, Notice, Text, Row } from "../components";
import { formatIndexDetail } from "./shared";
import { ApplyConfirm } from "./ApplyConfirm";
import { useVersionActions } from "./useVersionActions";
import { formatDateTime } from "../time";

export function Version({
  status,
  busy,
  onDownload,
  onApply,
}: {
  status: UpdateStatus;
  busy: boolean;
  onDownload: () => void;
  onApply: (confirmLowerLevel: boolean) => Promise<void>;
}) {
  const t = useT();
  const { latest, staged, last_apply: last } = status;
  const channelName = (c: UpdateChannel) => t(`updates.channel.${c}`);
  const low = status.lower_level;
  const actions = useVersionActions(onApply);
  const downloaded =
    staged !== null && latest !== null && staged.version === latest.version;
  return (
    <Card as="section" variant="ruled" stack headingId="version-heading" title={t("updates.version.title")} description={t("updates.version.desc")}>
      <p>
        {t("updates.version.runs")}{" "}
        <strong>{status.current_version || t("updates.unknown")}</strong>{" "}
        {t("updates.version.platform", { platform: status.platform })}
      </p>
      {!status.release_build && (
        <Text as="p" tone="muted">{t("updates.version.devBuild")}</Text>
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
              {latest.notes && (
                <>
                  <pre className="notes">{latest.notes}</pre>
                  <Text as="p" tone="muted">{t("updates.version.notesEnglish")}</Text>
                </>
              )}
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
          <Text as="p" tone="muted">
            {status.checked_at
              ? t("updates.version.checked", {
                  ago: formatAgo(status.checked_at, undefined, t),
                })
              : t("updates.version.notChecked")}
          </Text>
          {status.check_error && (
            <Notice kind="error">
              {t("updates.version.checkFailed", { error: status.check_error })}
            </Notice>
          )}
          {status.check_error && status.succeeded_at && !status.check_stale && (
            <Text as="p" tone="muted">
              {t("updates.version.lastSuccess", {
                ago: formatAgo(status.succeeded_at, undefined, t),
              })}
            </Text>
          )}
          {status.index_problem && (
            <Notice kind="warn" look="note" role="alert">
              {t(`updates.index.${status.index_problem}` as MessageKey, {
                detail:
                  status.index_problem === "invalid"
                    ? (status.index_detail ?? "")
                    : formatIndexDetail(status.index_detail),
              })}
            </Notice>
          )}
          {status.check_stale && (
            <Notice kind="warn" look="note" role="alert">
              {status.succeeded_at
                ? t("updates.version.stale", {
                    when: formatDateTime(status.succeeded_at),
                  })
                : t("updates.version.staleNever")}
            </Notice>
          )}
        </>
      )}

      {low && (
        <Notice
          kind="warn"
          look="note"
          role="alert"
          as="div"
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
        </Notice>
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
            <Text as="p" tone="muted">{t("updates.staged.checksumNote")}</Text>
          )}
        </div>
      )}
      {status.postgres && (
        <Text as="p" tone="muted" data-testid="updates-postgres-note">
          {t("updates.postgres.note")}
        </Text>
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
        <Text as="p" tone="muted" role="status">
          {t("updates.noStatusSocket")} {status.status_socket}
        </Text>
      )}
      {status.trust_fallback && (
        <Text as="p" tone="muted" role="status">
          {t("updates.trustFallback")} {status.trust_fallback}
        </Text>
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
      {last && !status.applying && last.outcome === "failed" && last.refused === "policy" && (
        <Notice kind="warn">
          {t("updates.last.policyRefused", { version: last.version })}
          {last.message ? ` ${applyMessageText(t, last)}` : ""}
        </Notice>
      )}
      {last && !status.applying && last.outcome !== "applied" && last.refused !== "policy" && (
        <Notice kind="error">
          {last.outcome === "rolled_back"
            ? t("updates.last.rolledBack", { version: last.version })
            : t("updates.last.notInstalled", { version: last.version })}
          {last.message ? ` ${applyMessageText(t, last)}` : ""}
        </Notice>
      )}
      {status.apply_blocked === "data_dir" && (
        <Notice kind="warn" look="note" as="div">
          <p>{t("updates.blocked.dataDir")}</p>
          <pre className="notes">sudo regulus host-sync</pre>
        </Notice>
      )}
      {status.apply_blocked === "data_dir_unsafe" && (
        <Notice kind="warn">{t("updates.blocked.dataDirUnsafe")}</Notice>
      )}
      {status.policy_refusal && (
        <Notice kind="warn">
          {t("updates.policy.refusal", { version: status.policy_refusal.version })}{" "}
          {applyMessageText(t, status.policy_refusal)} {t("updates.policy.change")}
        </Notice>
      )}
      {status.download_error && (
        <Notice kind="error">
          {t("updates.downloadFailed", { error: status.download_error })}
        </Notice>
      )}

      <Row actions as="p">
        {status.update_available && latest && !downloaded && !status.policy_refusal && (
          <Button
            onClick={onDownload}
            disabled={busy || status.downloading}
          >
            {t("updates.action.download", { version: latest.version })}
          </Button>
        )}
        {status.apply_available && staged && !status.policy_refusal && (
          <Button
            onClick={actions.ask}
            disabled={busy}
          >
            {t("updates.action.install", { version: staged.version })}
          </Button>
        )}
      </Row>
      {actions.confirming && staged && status.apply_available && (
        <ApplyConfirm
          title={t("updates.confirm.title", { version: staged.version })}
          text={t("updates.confirm.text", { version: staged.version })}
          lowerLabel={low ? t("updates.lower.confirm", { toLevel: channelName(low.to_level) }) : undefined}
          busy={busy}
          onConfirm={actions.apply}
          onCancel={actions.cancel}
        />
      )}
    </Card>
  );
}
