import { useCallback, useEffect, useMemo, useState } from "react";
import { ApiError, applyApt, can, fetchAgents, fetchApt, refreshApt, startRollout, stopApt, type Agent, type AptStatus, type RolloutStatus, type UpdateStatus } from "../api";
import { useT } from "../i18n";
import { useConnection } from "../live";
import { useSession } from "../session";
import { Button, Card, Notice, StatusBadge, Tag, Checkbox } from "../components";
import { errorMessage } from "../useApiList";
import { ApplyDialog } from "./ApplyDialog";
import { AptCard } from "./AptCard";
import { AptRunView } from "./AptRunView";
import { MeshCard } from "./MeshCard";
import { rowsOf } from "./rows";
import { UnitsCard } from "./UnitsCard";
import { IDLE_POLL_MS, POLL_MS } from "./shared";

// ServerUpdates is the design's "Hub aggiornamenti" for every server at once: a
// stack of cards for each, one for the operating system's packages (apt) and
// one for Regulus Mesh, with the servers to act on ticked. It reads the packages
// from GET /api/updates/apt and the servers from GET /api/agents; a hub that
// does not have the first (an older one) shows nothing here.
export function ServerUpdates({
  status,
  rollout,
  onRollout,
}: {
  status: UpdateStatus;
  rollout: RolloutStatus | null;
  onRollout: (r: RolloutStatus) => void;
}) {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const connection = useConnection();
  const [apt, setApt] = useState<AptStatus | null>(null);
  const [missing, setMissing] = useState(false);
  const [agents, setAgents] = useState<Agent[] | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [confirm, setConfirm] = useState<"security" | "all" | null>(null);

  const fail = useCallback(
    (err: unknown) => {
      if (err instanceof ApiError && err.status === 401) expired?.();
      else setError(errorMessage(err));
    },
    [expired],
  );

  const running = apt?.run?.state === "running";
  const load = useCallback(
    (signal: AbortSignal) => {
      fetchApt(signal).then(
        (a) => {
          setApt(a);
          setMissing(false);
        },
        (err: unknown) => {
          if (signal.aborted) return;
          // A hub without the endpoint answers 404: nothing to show.
          if (err instanceof ApiError && err.status === 404) setMissing(true);
        },
      );
      fetchAgents(signal, true).then(setAgents, () => undefined);
    },
    [],
  );
  useEffect(() => {
    const controller = new AbortController();
    load(controller.signal);
    return () => controller.abort();
  }, [load, connection, status.current_version]);
  useEffect(() => {
    const controller = new AbortController();
    const timer = window.setInterval(
      () => load(controller.signal),
      running ? POLL_MS : IDLE_POLL_MS,
    );
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [load, running]);

  const rows = useMemo(() => rowsOf(agents, apt), [agents, apt]);
  const aptOf = useCallback(
    (id: string) => apt?.servers.find((s) => s.id === id),
    [apt],
  );

  if (missing || apt === null) {
    return error ? (
      <Notice kind="error" card>
        {error}
      </Notice>
    ) : null;
  }

  const toggle = (id: string) =>
    setSelected((cur) => {
      const next = new Set(cur);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  const allIds = rows.filter((r) => r.online).map((r) => r.id);
  const allSelected =
    allIds.length > 0 && allIds.every((id) => selected.has(id));
  const chosen = rows.filter((r) => selected.has(r.id));
  const chosenApt = chosen.filter((r) => {
    const s = aptOf(r.id);
    return r.online && s?.reporting && s.supported;
  });

  const run = async (action: () => Promise<AptStatus>) => {
    setError("");
    setBusy(true);
    try {
      setApt(await action());
    } catch (err) {
      fail(err);
    } finally {
      setBusy(false);
    }
  };

  const meshRun = async (id: string, lowers: boolean) => {
    setError("");
    setBusy(true);
    try {
      onRollout(await startRollout(1, lowers, [id]));
    } catch (err) {
      fail(err);
    } finally {
      setBusy(false);
    }
  };

  const unitsOf = (id: string, isHub: boolean, online: boolean) => (isHub || !online ? undefined : (agents ?? []).find((a) => a.id === id));
  const aptBusy = busy || running;
  return (
    <Card
      as="section"
      variant="ruled"
      stack
      headingId="stack-heading"
      title={t("updates.stack.title")}
      actions={
        <Tag variant="redesign" title={t("settings.redesign.note")}>
          {t("settings.redesign")}
        </Tag>
      }
    >
      <p className="muted">{t("updates.stack.intro")}</p>
      {error && <Notice kind="error">{error}</Notice>}

      <div
        className="update-toolbar"
        role="group"
        aria-label={t("updates.apt.toolbar")}
      >
        <Checkbox labelClassName="update-check" checked={allSelected} disabled={allIds.length === 0} onChange={() => setSelected(allSelected ? new Set() : new Set(allIds)) } label={t("updates.stack.selectAll")} />
        <span className="muted mono">
          {t("updates.stack.selected", { count: chosen.length })}
        </span>
        <span className="update-toolbar-actions">
          <Button
            className="update-run-btn apt-refresh"
            disabled={aptBusy || chosenApt.length === 0}
            onClick={() =>
              void run(() => refreshApt(chosenApt.map((r) => r.id)))
            }
          >
            {t("updates.apt.refreshSelected")}
          </Button>
          <Button
            className="update-run-btn apt-security"
            disabled={aptBusy || chosenApt.length === 0}
            onClick={() => setConfirm("security")}
          >
            {t("updates.apt.applySecurity")}
          </Button>
          <Button
            className="update-run-btn apt"
            disabled={aptBusy || chosenApt.length === 0}
            onClick={() => setConfirm("all")}
          >
            {t("updates.apt.applyAll")}
          </Button>
        </span>
      </div>
      <p className="muted">
        {chosen.length === 0 ? t("updates.apt.noneSelected") + " " : ""}
        {t("updates.apt.order")}
      </p>

      {apt.run && (
        <AptRunView
          run={apt.run}
          names={Object.fromEntries(rows.map((r) => [r.id, r.name]))}
          onStop={() => void run(stopApt)}
          busy={busy}
        />
      )}

      {rows.length === 0 ? (
        <Notice kind="success">{t("updates.stack.none")}</Notice>
      ) : (
        rows.map((r) => (
          <div key={r.id} className="update-server">
            <div className="ws-section-head">
              <Checkbox labelClassName="update-check update-select" checked={selected.has(r.id)} disabled={!r.online} aria-label={t("updates.stack.select", { name: r.name })} onChange={() => toggle(r.id)}
                label={<><span className="ws-section-title">{r.name}</span>
                                {r.isHub && (
                                  <StatusBadge variant="pill" tone="ok">
                                    {t("updates.stack.hubBadge")}
                                  </StatusBadge>
                                )}</>}
              />
              {r.version && (
                <span className="muted mono">{r.version}</span>
              )}
            </div>
            {!r.online && !r.updateOnly && (
              <div className="offline-banner">
                <p>{t("updates.stack.offline")}</p>
              </div>
            )}
            <div
              className="updates-stack"
              role="group"
              aria-label={t("updates.stack.label", { name: r.name })}
            >
              <AptCard
                row={r}
                info={aptOf(r.id)}
                run={apt.run}
                busy={aptBusy}
                onRefresh={() => void run(() => refreshApt([r.id]))}
                onUpgrade={(scope) => {
                  setSelected(new Set([r.id]));
                  setConfirm(scope);
                }}
              />
              <MeshCard
                row={r}
                status={status}
                rollout={rollout}
                busy={busy}
                onUpdate={(lowers) => void meshRun(r.id, lowers)}
              />
              {/* The units of a remote agent, only when something is wrong or it
                  does not report: a server with everything in place is not
                  listed (#707). The hub's own server has the installation check. */}
              {unitsOf(r.id, r.isHub, r.online) && (
                <UnitsCard agent={unitsOf(r.id, r.isHub, r.online) as Agent} canRepair={can(session?.user, "core.update")} hideOk />
              )}
            </div>
          </div>
        ))
      )}

      {confirm && (
        <ApplyDialog
          scope={confirm}
          rows={chosen}
          maintenance={apt.window}
          aptOf={aptOf}
          busy={busy}
          onCancel={() => setConfirm(null)}
          onApply={(ids) => {
            const scope = confirm;
            setConfirm(null);
            void run(() => applyApt(ids, scope, true));
          }}
        />
      )}
    </Card>
  );
}
