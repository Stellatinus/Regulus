import { useCallback, useEffect, useState, type FormEvent } from "react";
import {
  ApiError,
  applyUpdate,
  repairHost,
  checkForUpdates,
  downloadUpdate,
  fetchRollout,
  fetchUpdates,
  startRollout,
  stopRollout,
  saveUpdateSettings,
  type RolloutAgent,
  type RolloutStatus,
  type UpdateChannel,
  type UpdateMode,
  type UpdateStatus,
  fetchAgents,
  type Agent,
} from "./api";
import { formatAgo, formatBytes, levelLowers, versionLabel } from "./format";
import { applyMessageText, rolloutMessageText } from "./hubTexts";
import { useT, type MessageKey } from "./i18n";
import { useConnection } from "./LiveProvider";
import { ServerUpdates } from "./ServerUpdates";
import { useSession } from "./session";

// The detail of an index problem is a version or a time (RFC 3339): a time is
// shown in the viewer's own format.
function formatIndexDetail(detail?: string): string {
  if (!detail) return "";
  const ms = /^\d{4}-\d\d-\d\dT/.test(detail) ? Date.parse(detail) : NaN;
  return Number.isNaN(ms) ? detail : new Date(ms).toLocaleString();
}
import { errorMessage } from "./useApiList";

// What the levels mean (alpha, beta, stable; major, minor, tiny). The docs on
// GitHub until Regulus has a site of its own (#666).
const LEVELS_DOC_URL =
  "https://github.com/Stellatinus/Regulus/blob/main/docs/release-levels.md";

const POLL_MS = 2000;
// How often the servers section asks again while no rollout runs: a server
// that connects after the hub restarted (or was updated) must show up without
// a reload (#531). The Nodes page reads its list at the same pace.
const IDLE_POLL_MS = 5000;

// UpdatesPage shows the version of the hub, whether a newer release exists, and
// lets those with core.update check, download and install it and choose how the
// hub behaves. Installing is done by a root helper of the hub's server, which
// checks the release again; the hub restarts in the middle of it.
export function UpdatesPage() {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const [status, setStatus] = useState<UpdateStatus | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [rollout, setRollout, rolloutError] = useRollout(
    status?.current_version ?? "",
  );

  // fail ends the login on a 401 and shows anything else.
  const fail = useCallback(
    (err: unknown) => {
      if (err instanceof ApiError && err.status === 401) expired?.();
      else setError(errorMessage(err));
    },
    [expired],
  );

  useEffect(() => {
    const controller = new AbortController();
    fetchUpdates(controller.signal).then(setStatus, (err: unknown) => {
      if (!controller.signal.aborted) fail(err);
    });
    return () => controller.abort();
  }, [fail]);

  // While the hub works in the background, ask again until it is done.
  const working =
    status?.downloading ||
    status?.checking ||
    status?.applying ||
    status?.host_repairing;
  useEffect(() => {
    if (!working) return;
    const controller = new AbortController();
    const timer = window.setInterval(() => {
      fetchUpdates(controller.signal).then(setStatus, () => {
        // keep what is shown; the next round tries again
      });
    }, POLL_MS);
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [working]);

  const run = async (action: () => Promise<UpdateStatus>) => {
    setError("");
    setBusy(true);
    try {
      setStatus(await action());
    } catch (err) {
      fail(err);
      // The hub may have recorded why (check_error); show it too.
      fetchUpdates().then(setStatus, () => undefined);
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      {error && (
        <p role="alert" className="settings-card">
          {error}
        </p>
      )}
      {status === null ? (
        !error && (
          <p role="status" className="settings-card">
            {t("updates.loading")}
          </p>
        )
      ) : (
        <>
          <ServerUpdates
            status={status}
            rollout={rollout}
            onRollout={setRollout}
          />
          <Version
            status={status}
            busy={busy}
            onCheck={() => void run(checkForUpdates)}
            onDownload={() => void run(downloadUpdate)}
            onApply={(confirmLowerLevel) =>
              run(() => applyUpdate(confirmLowerLevel))
            }
            onRepair={(items) => run(() => repairHost(items))}
          />
          <Servers
            rollout={rollout}
            setRollout={setRollout}
            loadError={rolloutError}
          />
          <Settings
            key={`${status.mode}/${status.channel}/${status.window_start ?? ""}/${status.window_end ?? ""}`}
            status={status}
            onSave={(mode, channel, window) =>
              run(() => saveUpdateSettings(mode, channel, window))
            }
          />
        </>
      )}
    </>
  );
}

const BACKUP_DOC =
  "https://github.com/Stellatinus/Regulus/blob/main/docs/backup.md";

// HostCheck lists what this version needs on the server and the server lacks
// (units, directories, settings), with a Repair button for each one the hub can
// create, and the manual commands as the other way: the button is not the only
// one, and a failed repair points at them. A backup comes before the manual
// reinstall.
function HostCheck({
  status,
  busy,
  needsInstaller,
  onRepair,
}: {
  status: UpdateStatus;
  busy: boolean;
  needsInstaller: boolean;
  onRepair: (items: string[]) => Promise<void>;
}) {
  const t = useT();
  const host = status.host;
  const items = host?.items ?? [];
  const fixable = items.filter((i) => i.fixable);
  // Missing units that have no item to repair (an older hub sends none).
  const unlisted = (host?.missing ?? []).filter(
    (u) => !items.some((i) => i.name === u),
  );
  const repair = status.host_repair;
  const waiting = status.host_repairing === true || busy;
  const sudoFix = fixable.length > 0 || repair?.state === "failed";
  return (
    <div
      role="status"
      className="note warn"
      aria-label={t("updates.host.label")}
    >
      {host && <p>{t("updates.host.intro")}</p>}
      {(host?.differ?.length ?? 0) > 0 && (
        <p>
          {t("updates.host.differ", { units: (host?.differ ?? []).join(", ") })}
        </p>
      )}
      {unlisted.length > 0 && (
        <p>{t("updates.host.missing", { units: unlisted.join(", ") })}</p>
      )}
      {items.length > 0 && (
        <>
          <p>{t("updates.host.itemsIntro")}</p>
          <ul className="host-items">
            {items.map((i) => (
              <li key={i.id}>
                <span>
                  {t(`updates.host.kind.${i.kind}`)} <code>{i.name}</code>:{" "}
                  {t(`updates.host.status.${i.status}`)}
                </span>{" "}
                {i.fixable ? (
                  <button
                    type="button"
                    disabled={waiting}
                    aria-label={t("updates.host.repairOne", { name: i.name })}
                    onClick={() => void onRepair([i.id])}
                  >
                    {t("updates.host.repair")}
                  </button>
                ) : (
                  <span className="muted">{t("updates.host.notFixable")}</span>
                )}
              </li>
            ))}
          </ul>
          {fixable.length > 1 && (
            <button
              type="button"
              disabled={waiting}
              onClick={() => void onRepair(fixable.map((i) => i.id))}
            >
              {t("updates.host.repairAll")}
            </button>
          )}
          {fixable.length > 0 && (
            <p className="muted">{t("updates.host.repairNote")}</p>
          )}
        </>
      )}
      {status.host_repairing && (
        <p role="status">{t("updates.host.repairing")}</p>
      )}
      {repair?.state === "done" && !status.host_repairing && (
        <>
          <p role="status">{t("updates.host.repaired")}</p>
          {(repair.changes?.length ?? 0) > 0 && (
            <pre className="notes">{(repair.changes ?? []).join("\n")}</pre>
          )}
        </>
      )}
      {repair?.state === "failed" && !status.host_repairing && (
        <p role="alert">
          {t("updates.host.repairFailed", { error: repair.error ?? "" })}
        </p>
      )}
      {(sudoFix || needsInstaller) && (
        <p>
          {t("updates.host.backupFirst")}{" "}
          <a href={BACKUP_DOC} target="_blank" rel="noreferrer">
            {t("updates.host.backupLink")}
          </a>
        </p>
      )}
      {sudoFix && (
        <>
          <p>{t("updates.host.syncFix")}</p>
          <pre className="notes">sudo regulus host-sync</pre>
        </>
      )}
      {needsInstaller && (
        <>
          <p>{t("updates.host.fix")}</p>
          <pre className="notes">
            {`curl -fsSLO https://github.com/Stellatinus/Regulus/releases/download/v${status.current_version}/install.sh && sh install.sh --version ${status.current_version}`}
          </pre>
        </>
      )}
    </div>
  );
}

// useRollout keeps the state of updating the servers for the whole page (the
// per-server cards and the section below them read the same one). It is read
// when the page opens, again whenever the stream to the hub comes back (the
// hub may have restarted on a new version, and the answer kept here belongs to
// the old one, #531), and every few seconds after that, faster while a rollout
// runs.
function useRollout(
  hubVersion: string,
): [RolloutStatus | null, (r: RolloutStatus) => void, string] {
  const session = useSession();
  const expired = session?.expired;
  const connection = useConnection();
  const [rollout, setRollout] = useState<RolloutStatus | null>(null);
  const [error, setError] = useState("");
  const running = rollout?.state === "running";
  useEffect(() => {
    // The hub's version arrives with the page's own state; reading before it
    // would read twice, and again when it changes means "an update finished"
    // (the servers behind it are not the same as before).
    if (!hubVersion) return;
    const controller = new AbortController();
    fetchRollout(controller.signal).then(
      (r) => {
        setRollout(r);
        setError("");
      },
      (err: unknown) => {
        if (controller.signal.aborted) return;
        if (err instanceof ApiError && err.status === 401) expired?.();
        else setError(errorMessage(err));
      },
    );
    return () => controller.abort();
  }, [expired, connection, hubVersion]);
  useEffect(() => {
    const controller = new AbortController();
    const timer = window.setInterval(
      () => {
        // A hub that is restarting makes a read fail; the next one answers.
        fetchRollout(controller.signal).then(setRollout, () => undefined);
      },
      running ? POLL_MS : IDLE_POLL_MS,
    );
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [running]);
  return [rollout, setRollout, error];
}

function Version({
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
    <section
      className="settings-card settings-card-stack"
      aria-labelledby="version-heading"
    >
      <div className="settings-card-head">
        <h3 id="version-heading" className="settings-card-title">
          {t("updates.version.title")}
        </h3>
      </div>
      <p>
        {t("updates.version.runs")}{" "}
        <strong>{status.current_version || t("updates.unknown")}</strong>{" "}
        {t("updates.version.platform", { platform: status.platform })}
      </p>
      {!status.release_build && (
        <p className="muted">{t("updates.version.devBuild")}</p>
      )}
      {!status.checks_enabled && (
        <p role="status">
          {t("updates.version.checksOffBefore")}
          <code>updates.check</code>
          {t("updates.version.checksOffAfter")}
        </p>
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
              <p role="status">
                {t("updates.version.upToDate", {
                  channel: channelName(status.channel),
                  version: latest.version,
                })}
              </p>
            )
          )}
          {status.release_build &&
            !latest &&
            status.checked_at &&
            !status.check_error && (
              <p role="status">
                {t("updates.version.noRelease", {
                  channel: channelName(status.channel),
                })}
              </p>
            )}
          <p className="muted">
            {status.checked_at
              ? t("updates.version.checked", {
                  ago: formatAgo(status.checked_at, undefined, t),
                })
              : t("updates.version.notChecked")}
          </p>
          {status.check_error && (
            <p role="alert">
              {t("updates.version.checkFailed", { error: status.check_error })}
            </p>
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
      {status.downloading && <p role="status">{t("updates.downloading")}</p>}
      {status.applying && (
        <p role="status">
          {t("updates.applying.head", {
            what: staged?.version ?? t("updates.applying.theUpdate"),
          })}{" "}
          {t("updates.applying.rest")}
        </p>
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
        <p role="alert">
          {t("updates.stalled")}{" "}
          <code>systemctl enable --now regulus-update.path</code>.
        </p>
      )}
      {last && !status.applying && last.outcome === "applied" && (
        <p role="status">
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
        </p>
      )}
      {last && !status.applying && last.outcome !== "applied" && (
        <p role="alert">
          {last.outcome === "rolled_back"
            ? t("updates.last.rolledBack", { version: last.version })
            : t("updates.last.notInstalled", { version: last.version })}
          {last.message ? ` ${applyMessageText(t, last)}` : ""}
        </p>
      )}
      {status.download_error && (
        <p role="alert">
          {t("updates.downloadFailed", { error: status.download_error })}
        </p>
      )}

      <p className="row-actions">
        <button
          type="button"
          onClick={onCheck}
          disabled={busy || status.checking || !status.checks_enabled}
        >
          {status.checking
            ? t("updates.action.checking")
            : t("updates.action.checkNow")}
        </button>
        {status.update_available && latest && !downloaded && (
          <button
            type="button"
            onClick={onDownload}
            disabled={busy || status.downloading}
          >
            {t("updates.action.download", { version: latest.version })}
          </button>
        )}
        {status.apply_available && staged && !confirming && (
          <button
            type="button"
            onClick={() => setConfirming(true)}
            disabled={busy}
          >
            {t("updates.action.install", { version: staged.version })}
          </button>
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
            <button
              type="button"
              disabled={busy || (low !== undefined && !lowerOk)}
              onClick={() => {
                setConfirming(false);
                const confirmed = low !== undefined && lowerOk;
                setLowerOk(false);
                void onApply(confirmed);
              }}
            >
              {t("updates.action.installNow")}
            </button>
            <button
              type="button"
              onClick={() => {
                setConfirming(false);
                setLowerOk(false);
              }}
            >
              {t("updates.action.cancel")}
            </button>
          </p>
        </div>
      )}
    </section>
  );
}

function Settings({
  status,
  onSave,
}: {
  status: UpdateStatus;
  onSave: (
    mode: UpdateMode,
    channel: UpdateChannel,
    window: { start: string; end: string },
  ) => Promise<void>;
}) {
  const t = useT();
  const [mode, setMode] = useState<UpdateMode>(status.mode);
  const [channel, setChannel] = useState<UpdateChannel>(status.channel);
  const [start, setStart] = useState(status.window_start || "03:00");
  const [end, setEnd] = useState(status.window_end || "05:00");
  const windowChanged =
    mode === "automatic" &&
    (start !== status.window_start || end !== status.window_end);
  const changed =
    mode !== status.mode || channel !== status.channel || windowChanged;
  const valid =
    mode !== "automatic" || (start !== "" && end !== "" && start !== end);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    void onSave(mode, channel, { start, end });
  };

  return (
    <section
      className="settings-card settings-card-stack"
      aria-labelledby="update-settings-heading"
    >
      <div className="settings-card-head">
        <h3 id="update-settings-heading" className="settings-card-title">
          {t("updates.settings.title")}
        </h3>
      </div>
      <form onSubmit={submit}>
        <fieldset>
          <legend>{t("updates.settings.when")}</legend>
          <label className="choice">
            <input
              type="radio"
              name="mode"
              value="manual"
              checked={mode === "manual"}
              onChange={() => setMode("manual")}
            />
            {t("updates.mode.manual")}
          </label>
          <label className="choice">
            <input
              type="radio"
              name="mode"
              value="download"
              checked={mode === "download"}
              onChange={() => setMode("download")}
            />
            {t("updates.mode.download")}
          </label>
          <label className="choice">
            <input
              type="radio"
              name="mode"
              value="automatic"
              checked={mode === "automatic"}
              disabled={!status.apply_enabled}
              onChange={() => setMode("automatic")}
            />
            {t("updates.mode.automatic")}
          </label>
          {!status.apply_enabled && (
            <p className="muted">{t("updates.settings.applyOff")}</p>
          )}
          {mode === "automatic" && (
            <p className="row-actions">
              <label>
                {t("updates.settings.windowStarts")}
                <input
                  type="time"
                  value={start}
                  onChange={(e) => setStart(e.target.value)}
                />
              </label>
              <label>
                {t("updates.settings.windowEnds")}
                <input
                  type="time"
                  value={end}
                  onChange={(e) => setEnd(e.target.value)}
                />
              </label>
            </p>
          )}
          {mode === "automatic" && (
            <p className="muted">{t("updates.settings.windowNote")}</p>
          )}
        </fieldset>
        <label>
          {t("updates.settings.channel")}
          <select
            value={channel}
            onChange={(e) => setChannel(e.target.value as UpdateChannel)}
          >
            <option value="stable">
              {t("updates.settings.channelStable")}
            </option>
            <option value="beta">{t("updates.settings.channelBeta")}</option>
            <option value="alpha">{t("updates.settings.channelAlpha")}</option>
          </select>
        </label>
        <button type="submit" disabled={!changed || !valid}>
          {t("updates.action.save")}
        </button>
      </form>
    </section>
  );
}

const AGENT_STATUS: Record<RolloutAgent["status"], MessageKey> = {
  pending: "updates.agent.pending",
  offered: "updates.agent.offered",
  installing: "updates.agent.installing",
  updated: "updates.agent.updated",
  failed: "updates.agent.failed",
  skipped: "updates.agent.skipped",
  unknown: "updates.agent.unknown",
};

// WaitingServers names the servers that run an older version than the hub but
// are not connected: they are offered for an update once they connect (#531).
function WaitingServers({ waiting }: { waiting: RolloutAgent[] }) {
  const t = useT();
  return (
    <>
      <p role="status">
        {waiting.length === 1
          ? t("updates.rollout.waitingOne")
          : t("updates.rollout.waitingMany", { count: waiting.length })}
      </p>
      <ul aria-label={t("updates.rollout.waitingLabel")}>
        {waiting.map((a) => (
          <li key={a.id}>
            {t("updates.rollout.runs", {
              name: a.hostname || a.id,
              version: a.from,
            })}
          </li>
        ))}
      </ul>
    </>
  );
}

// Servers shows the managed servers that run an older version than the hub and
// updates them to it, a few at a time, stopping at the first failure.
function Servers({
  rollout,
  setRollout,
  loadError,
}: {
  rollout: RolloutStatus | null;
  setRollout: (r: RolloutStatus) => void;
  loadError: string;
}) {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const [actionError, setError] = useState("");
  const error = actionError || loadError;
  const [busy, setBusy] = useState(false);
  const [wave, setWave] = useState(1);
  // The yes to servers that would move to a less stable level, asked once for
  // the group (#487).
  const [lowerOk, setLowerOk] = useState(false);

  const fail = useCallback(
    (err: unknown) => {
      if (err instanceof ApiError && err.status === 401) expired?.();
      else setError(errorMessage(err));
    },
    [expired],
  );

  const connection = useConnection();

  // The connected servers, to name those the rollout cannot update. A list
  // that cannot be loaded leaves the exceptions out; it is not an error.
  const [agents, setAgents] = useState<Agent[] | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    fetchAgents(controller.signal).then(setAgents, () => undefined);
    return () => controller.abort();
  }, [rollout?.state, rollout?.target, connection]);

  const run = async (action: () => Promise<RolloutStatus>) => {
    setError("");
    setBusy(true);
    try {
      setRollout(await action());
    } catch (err) {
      fail(err);
    } finally {
      setBusy(false);
    }
  };

  if (rollout === null) return error ? <p role="alert">{error}</p> : null;

  const behind = rollout.candidates;
  const waiting = rollout.waiting ?? [];
  const lowers = rollout.lowers_level ?? 0;
  const targetLevel = rollout.target_level ?? "stable";
  const toLevelName = t(`updates.channel.${targetLevel}`);
  // The versions of the servers that would move to a less stable level, as a
  // person says them ("0.4.1 beta 4").
  const lowerFrom = [
    ...new Set(
      behind
        .filter((a) => levelLowers(a.from, rollout.target))
        .map((a) => versionLabel(a.from)),
    ),
  ].join(", ");
  // Connected servers on another version that the rollout cannot update (an
  // agent without the update helper, or not managed by an agent that can be
  // updated): listed as exceptions under "all up to date".
  const exceptions = (Array.isArray(agents) ? agents : []).filter(
    (a) =>
      a.version &&
      a.version !== rollout.target &&
      !behind.some((b) => b.id === a.id) &&
      a.status !== "revoked",
  );
  const finished = rollout.state !== "idle" && rollout.state !== "running";
  return (
    <section
      className="settings-card settings-card-stack"
      aria-labelledby="servers-heading"
    >
      <div className="settings-card-head">
        <h3 id="servers-heading" className="settings-card-title">
          {t("updates.rollout.title")}
        </h3>
      </div>
      {error && <p role="alert">{error}</p>}
      <p>
        {t("updates.rollout.intro")}
        <strong>{rollout.target || t("updates.unknown")}</strong>
        {t("updates.rollout.introAfter")}
      </p>

      {rollout.state === "running" && (
        <>
          <p role="status">
            {t("updates.rollout.running", { size: rollout.wave_size ?? 1 })}
          </p>
          <AgentRows
            agents={rollout.agents}
            label={t("updates.rollout.progress")}
          />
          <p className="row-actions">
            <button
              type="button"
              onClick={() => void run(stopRollout)}
              disabled={busy}
            >
              {t("updates.action.stop")}
            </button>
          </p>
        </>
      )}

      {rollout.state !== "running" && (
        <>
          {behind.length === 0 ? (
            <>
              {waiting.length === 0 ? (
                <p role="status">
                  {t("updates.rollout.allCurrent", { target: rollout.target })}
                </p>
              ) : (
                <WaitingServers waiting={waiting} />
              )}
              {exceptions.length > 0 && (
                <>
                  <p>{t("updates.rollout.exceptions")}</p>
                  <ul aria-label={t("updates.rollout.exceptionsLabel")}>
                    {exceptions.map((a) => (
                      <li key={a.id}>
                        {t("updates.rollout.runs", {
                          name: a.name || a.hostname || a.id,
                          version: a.version,
                        })}
                      </li>
                    ))}
                  </ul>
                </>
              )}
            </>
          ) : (
            <>
              <p role="status">
                {behind.length === 1
                  ? t("updates.rollout.behindOne")
                  : t("updates.rollout.behindMany", { count: behind.length })}
              </p>
              <ul aria-label={t("updates.rollout.behindLabel")}>
                {behind.map((a) => (
                  <li key={a.id}>
                    {t("updates.rollout.runs", {
                      name: a.hostname || a.id,
                      version: a.from,
                    })}
                  </li>
                ))}
              </ul>
              {waiting.length > 0 && <WaitingServers waiting={waiting} />}
              {lowers > 0 && (
                <div
                  role="alert"
                  className="note warn"
                  aria-label={t("updates.lower.label")}
                >
                  <p>
                    <strong>
                      {t(
                        lowers === 1
                          ? "updates.lower.serversOne"
                          : "updates.lower.serversMany",
                        {
                          count: lowers,
                          toLevel: toLevelName,
                          versions: lowerFrom,
                        },
                      )}
                    </strong>
                  </p>
                  <p>
                    {t("updates.lower.serversMeaning", {
                      toLevel: toLevelName,
                    })}
                  </p>
                  <label className="choice">
                    <input
                      type="checkbox"
                      checked={lowerOk}
                      onChange={(e) => setLowerOk(e.target.checked)}
                    />
                    {t("updates.lower.serversConfirm")} ({lowerFrom} →{" "}
                    {versionLabel(rollout.target)}){" "}
                    <a href={LEVELS_DOC_URL} target="_blank" rel="noreferrer">
                      {t("updates.lower.levelsLink")}
                    </a>
                  </label>
                </div>
              )}
              <p className="row-actions">
                <label>
                  {t("updates.rollout.atATime")}
                  <select
                    value={wave}
                    onChange={(e) => setWave(Number(e.target.value))}
                  >
                    <option value={1}>1</option>
                    <option value={3}>3</option>
                    <option value={10}>10</option>
                    <option value={100}>{t("updates.rollout.all")}</option>
                  </select>
                </label>
                <button
                  type="button"
                  onClick={() =>
                    void run(() => startRollout(wave, lowers > 0 && lowerOk))
                  }
                  disabled={busy || (lowers > 0 && !lowerOk)}
                >
                  {behind.length === 1
                    ? t("updates.rollout.updateOne", { target: rollout.target })
                    : t("updates.rollout.updateMany", {
                        count: behind.length,
                        target: rollout.target,
                      })}
                </button>
              </p>
            </>
          )}
          {finished && rollout.agents.length > 0 && (
            <>
              <p className="muted">
                {t(
                  rollout.state === "done"
                    ? rollout.finished_at
                      ? "updates.rollout.lastDoneAgo"
                      : "updates.rollout.lastDone"
                    : rollout.state === "stopped"
                      ? rollout.finished_at
                        ? "updates.rollout.lastStoppedAgo"
                        : "updates.rollout.lastStopped"
                      : rollout.finished_at
                        ? "updates.rollout.lastFailedAgo"
                        : "updates.rollout.lastFailed",
                  {
                    ago: rollout.finished_at
                      ? formatAgo(rollout.finished_at, undefined, t)
                      : "",
                  },
                )}
              </p>
              <AgentRows
                agents={rollout.agents}
                label={t("updates.rollout.lastLabel")}
              />
            </>
          )}
        </>
      )}
    </section>
  );
}

function AgentRows({
  agents,
  label,
}: {
  agents: RolloutAgent[];
  label: string;
}) {
  const t = useT();
  return (
    <ul aria-label={label}>
      {agents.map((a) => (
        <li key={a.id}>
          {t(
            a.message && (a.status === "failed" || a.status === "unknown")
              ? "updates.agent.rowMessage"
              : "updates.agent.row",
            {
              name: a.hostname || a.id,
              from: a.from,
              status: t(AGENT_STATUS[a.status]),
              message: rolloutMessageText(t, a),
            },
          )}
        </li>
      ))}
    </ul>
  );
}
