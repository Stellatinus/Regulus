import { useCallback, useEffect, useState, type FormEvent } from "react";
import {
  ApiError,
  applyUpdate,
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
import { Button, Card, ChoiceCard, ChoiceGrid, Field, Hint, Notice, SettingRow, Switch } from "./components";
import { AutoUpdateCard } from "./settings/AutoUpdateCard";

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
export function useUpdateStatus() {
  const session = useSession();
  const expired = session?.expired;
  const [status, setStatus] = useState<UpdateStatus | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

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

  return { status, error, busy, run };
}

export function UpdatesPage() {
  const t = useT();
  const { status, error, busy, run } = useUpdateStatus();
  const [rollout, setRollout, rolloutError] = useRollout(
    status?.current_version ?? "",
  );

  return (
    <>
      {error && (
        <Notice kind="error" card>
          {error}
        </Notice>
      )}
      {status === null ? (
        !error && (
          <Notice kind="success" card>
            {t("updates.loading")}
          </Notice>
        )
      ) : (
        <>
          <Settings
            key={`${status.mode}/${status.channel}/${status.window_start ?? ""}/${status.window_end ?? ""}`}
            status={status}
            busy={busy}
            onCheck={() => void run(checkForUpdates)}
            onSave={(mode, channel, window) =>
              run(() => saveUpdateSettings(mode, channel, window))
            }
          />
          <AutoUpdateCard kind="apt" />
          <AutoUpdateCard kind="system" />
          <ServerUpdates
            status={status}
            rollout={rollout}
            onRollout={setRollout}
          />
          <Version
            status={status}
            busy={busy}
            onDownload={() => void run(downloadUpdate)}
            onApply={(confirmLowerLevel) =>
              run(() => applyUpdate(confirmLowerLevel))
            }
          />
          <Servers
            rollout={rollout}
            setRollout={setRollout}
            loadError={rolloutError}
          />
        </>
      )}
    </>
  );
}

// needsInstaller says whether some unit needs install.sh because the Repair
// button cannot make it (#254): the hub says which it can (internal/hostsync).
export function needsInstaller(status: UpdateStatus): boolean {
  const host = status.host;
  return (
    (host?.differ?.length ?? 0) > 0 ||
    (host?.items ?? []).some((i) => !i.fixable) ||
    (host?.missing ?? []).some(
      (u) => !(host?.items ?? []).some((i) => i.name === u && i.fixable),
    )
  );
}

const BACKUP_DOC =
  "https://github.com/Stellatinus/Regulus/blob/main/docs/backup.md";

// HostCheck lists what this version needs on the server and the server lacks
// (units, directories, settings), with a Repair button for each one the hub can
// create, and the manual commands as the other way: the button is not the only
// one, and a failed repair points at them. A backup comes before the manual
// reinstall.
export function HostCheck({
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
                  <Button
                    disabled={waiting}
                    aria-label={t("updates.host.repairOne", { name: i.name })}
                    onClick={() => void onRepair([i.id])}
                  >
                    {t("updates.host.repair")}
                  </Button>
                ) : (
                  <span className="muted">{t("updates.host.notFixable")}</span>
                )}
              </li>
            ))}
          </ul>
          {fixable.length > 1 && (
            <Button
              disabled={waiting}
              onClick={() => void onRepair(fixable.map((i) => i.id))}
            >
              {t("updates.host.repairAll")}
            </Button>
          )}
          {fixable.length > 0 && (
            <p className="muted">{t("updates.host.repairNote")}</p>
          )}
        </>
      )}
      {status.host_repairing && (
        <Notice kind="success">{t("updates.host.repairing")}</Notice>
      )}
      {repair?.state === "done" && !status.host_repairing && (
        <>
          <Notice kind="success">{t("updates.host.repaired")}</Notice>
          {(repair.changes?.length ?? 0) > 0 && (
            <pre className="notes">{(repair.changes ?? []).join("\n")}</pre>
          )}
        </>
      )}
      {repair?.state === "failed" && !status.host_repairing && (
        <Notice kind="error">
          {t("updates.host.repairFailed", { error: repair.error ?? "" })}
        </Notice>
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
  const [confirming, setConfirming] = useState(false);
  // The yes to an update that moves to a less stable level (#487).
  const low = status.lower_level;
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

// Settings is the first card of Mesh updates, as design V4: download
// automatically, apply automatically, the channel. The choices map onto the
// three modes of the hub (manual, download, automatic). How often the hub
// checks is fixed at six hours for now, so that select is drawn and disabled
// (#867); Check now asks at once.
function Settings({
  status,
  busy,
  onCheck,
  onSave,
}: {
  status: UpdateStatus;
  busy: boolean;
  onCheck: () => void;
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
  const download = mode !== "manual";
  const apply = mode === "automatic";
  const windowChanged =
    apply && (start !== status.window_start || end !== status.window_end);
  const changed =
    mode !== status.mode || channel !== status.channel || windowChanged;
  const valid = !apply || (start !== "" && end !== "" && start !== end);
  const channels: { id: UpdateChannel; name: MessageKey; desc: MessageKey }[] = [
    { id: "stable", name: "updates.settings.channelStable", desc: "settings.updates.stableDesc" },
    { id: "beta", name: "settings.updates.betaName", desc: "settings.updates.betaDesc" },
    { id: "alpha", name: "settings.updates.alphaName", desc: "settings.updates.alphaDesc" },
  ];

  const submit = (e: FormEvent) => {
    e.preventDefault();
    void onSave(mode, channel, { start, end });
  };

  return (
    <Card
      as="form"
      variant="ruled"
      stack
      headingId="update-settings-heading"
      title={t("settings.updates.hubTitle")}
      description={t("settings.updates.hubDesc")}
      onSubmit={submit}
    >
      <SettingRow id="upd-download" label={t("settings.updates.download")} hint={t("settings.updates.downloadHint")}>
        <Switch
          id="upd-download"
          checked={download}
          onChange={(on) => setMode(on ? "download" : "manual")}
        />
      </SettingRow>
      <SettingRow id="upd-interval" label={t("settings.updates.interval")} hint={t("settings.updates.intervalHint")}>
        <span className="row-actions">
          <span title={t("settings.updates.intervalSoon")}>
            <select id="upd-interval" disabled value="6h">
              <option value="6h">{t("settings.updates.every6h")}</option>
            </select>
          </span>
          <Button variant="action" busy={busy || status.checking} disabled={!status.checks_enabled} onClick={onCheck}>
            {status.checking ? t("updates.action.checking") : t("updates.action.checkNow")}
          </Button>
        </span>
      </SettingRow>
      <SettingRow id="upd-apply" label={t("settings.updates.apply")} hint={!status.apply_enabled ? t("updates.settings.applyOff") : t("settings.updates.applyHint")}>
        <Switch
          id="upd-apply"
          checked={apply}
          disabled={!download || !status.apply_enabled}
          onChange={(on) => setMode(on ? "automatic" : "download")}
        />
      </SettingRow>
      {apply && (
        <>
          <div className="field-grid">
            <Field label={t("updates.settings.windowStarts")}>
              <input type="time" value={start} onChange={(e) => setStart(e.target.value)} />
            </Field>
            <Field label={t("updates.settings.windowEnds")}>
              <input type="time" value={end} onChange={(e) => setEnd(e.target.value)} />
            </Field>
          </div>
          <Hint>{t("updates.settings.windowNote")}</Hint>
        </>
      )}
      <div>
        <p className="label">{t("updates.settings.channel")}</p>
        <ChoiceGrid label={t("updates.settings.channel")}>
          {channels.map((c) => (
            <ChoiceCard key={c.id} name={t(c.name)} description={t(c.desc)} selected={channel === c.id} onSelect={() => setChannel(c.id)} />
          ))}
        </ChoiceGrid>
      </div>
      <div className="card-actions">
        <Button type="submit" variant="cta" disabled={!changed || !valid}>
          {t("updates.action.save")}
        </Button>
      </div>
    </Card>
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
      <Notice kind="success">
        {waiting.length === 1
          ? t("updates.rollout.waitingOne")
          : t("updates.rollout.waitingMany", { count: waiting.length })}
      </Notice>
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

  if (rollout === null) return error ? <Notice kind="error">{error}</Notice> : null;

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
    <Card as="section" variant="ruled" stack headingId="servers-heading" title={t("updates.rollout.title")}>
      {error && <Notice kind="error">{error}</Notice>}
      <p>
        {t("updates.rollout.intro")}
        <strong>{rollout.target || t("updates.unknown")}</strong>
        {t("updates.rollout.introAfter")}
      </p>

      {rollout.state === "running" && (
        <>
          <Notice kind="success">
            {t("updates.rollout.running", { size: rollout.wave_size ?? 1 })}
          </Notice>
          <AgentRows
            agents={rollout.agents}
            label={t("updates.rollout.progress")}
          />
          <p className="row-actions">
            <Button
              onClick={() => void run(stopRollout)}
              disabled={busy}
            >
              {t("updates.action.stop")}
            </Button>
          </p>
        </>
      )}

      {rollout.state !== "running" && (
        <>
          {behind.length === 0 ? (
            <>
              {waiting.length === 0 ? (
                <Notice kind="success">
                  {t("updates.rollout.allCurrent", { target: rollout.target })}
                </Notice>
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
              <Notice kind="success">
                {behind.length === 1
                  ? t("updates.rollout.behindOne")
                  : t("updates.rollout.behindMany", { count: behind.length })}
              </Notice>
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
                <Button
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
                </Button>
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
    </Card>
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
