import { useCallback, useEffect, useState } from "react";
import { ApiError, startRollout, stopRollout, type RolloutStatus, fetchAgents, type Agent } from "../api";
import { formatAgo, levelLowers, versionLabel } from "../format";
import { useT } from "../i18n";
import { useConnection } from "../live";
import { useSession } from "../session";
import { errorMessage } from "../useApiList";
import { Button, Card, Notice, Field, Select } from "../components";
import { ApplyConfirm } from "./ApplyConfirm";
import { AgentRows } from "./AgentRows";
import { WaitingServers } from "./WaitingServers";
import { LEVELS_DOC_URL } from "./shared";

// Servers shows the managed servers that run an older version than the hub and
// updates them to it, a few at a time, stopping at the first failure.
export function Servers({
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
  // The confirmation dialog of the update; the yes to servers that would move
  // to a less stable level is asked once for the group, inside it (#487, #693).
  const [confirming, setConfirming] = useState(false);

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
    // A server that connects, or reports another version, changes who is
    // behind and who is waiting: read the list again then (#695).
  }, [rollout?.state, rollout?.target, connection, rollout?.candidates?.length, rollout?.waiting?.length]);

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
  // Servers that are connected and have not said which version they run: the
  // page cannot call them up to date (#695).
  const unreported = (Array.isArray(agents) ? agents : []).filter((a) => a.status === "connected" && !a.version);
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
              {waiting.length === 0 && unreported.length === 0 && (
                <Notice kind="success">
                  {t("updates.rollout.allCurrent", { target: rollout.target })}
                </Notice>
              )}
              {waiting.length > 0 && <WaitingServers waiting={waiting} />}
              {unreported.length > 0 && (
                <Notice kind="info">
                  {t("updates.rollout.unreported", { names: unreported.map((a) => a.name || a.hostname || a.id).join(", ") })}
                </Notice>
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
                </div>
              )}
              <p className="row-actions">
                <Field label={t("updates.rollout.atATime")}>
                  <Select
                    value={wave}
                    onChange={(e) => setWave(Number(e.target.value))}
                    options={[
                      { value: 1, label: "1" },
                      { value: 3, label: "3" },
                      { value: 10, label: "10" },
                      { value: 100, label: t("updates.rollout.all") },
                    ]}
                  />
                </Field>
                <Button onClick={() => setConfirming(true)} disabled={busy}>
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
      {confirming && (
        <ApplyConfirm
          title={t("updates.rollout.confirmTitle", { target: rollout.target })}
          text={t(behind.length === 1 ? "updates.rollout.confirmOne" : "updates.rollout.confirmMany", {
            count: behind.length,
            target: rollout.target,
            wave,
          })}
          lowerLabel={
            lowers > 0 ? (
              <>
                {t("updates.lower.serversConfirm")} ({lowerFrom} → {versionLabel(rollout.target)}){" "}
                <a href={LEVELS_DOC_URL} target="_blank" rel="noreferrer">
                  {t("updates.lower.levelsLink")}
                </a>
              </>
            ) : undefined
          }
          busy={busy}
          onConfirm={(lowerOk) => {
            setConfirming(false);
            void run(() => startRollout(wave, lowers > 0 && lowerOk));
          }}
          onCancel={() => setConfirming(false)}
        />
      )}
    </Card>
  );
}
