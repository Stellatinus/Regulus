import { useCallback, useEffect, useMemo, useState } from "react";
import {
  ApiError,
  applyApt,
  fetchAgents,
  fetchApt,
  refreshApt,
  startRollout,
  stopApt,
  type Agent,
  type AptRun,
  type AptRunServer,
  type AptServer,
  type AptStatus,
  type RolloutStatus,
  type UpdateStatus,
} from "./api";
import { formatAgo } from "./format";
import { catalogs, useT, type MessageKey } from "./i18n";
import { useConnection } from "./LiveProvider";
import { useSession } from "./session";
import { Button, Card, DetailsDialog, Notice, Tag } from "./components";
import { errorMessage } from "./useApiList";

const POLL_MS = 2000;
const IDLE_POLL_MS = 5000;
// How many package names a card shows before "+N more".
const TAGS_SHOWN = 12;
// How many packages a confirmation lists for one server.
const DIALOG_SHOWN = 40;

// The hub's own server has this id (internal/hub, BuiltinAgentID).
const HUB_ID = "local";

export interface ServerRow {
  id: string;
  name: string;
  online: boolean;
  version: string;
  isHub: boolean;
  updateOnly: boolean;
}

function rowsOf(agents: Agent[] | null, apt: AptStatus | null): ServerRow[] {
  const rows: ServerRow[] = [];
  const seen = new Set<string>();
  for (const a of Array.isArray(agents) ? agents : []) {
    if (a.status === "revoked") continue;
    seen.add(a.id);
    rows.push({
      id: a.id,
      name: a.name || a.hostname || a.id,
      online: a.status === "connected" && !a.update_only,
      version: a.version,
      isHub: a.id === HUB_ID,
      updateOnly: a.update_only === true,
    });
  }
  // Servers the packages endpoint knows and the list does not (the list could
  // not be read): they are connected, since the hub only lists those.
  for (const s of Array.isArray(apt?.servers) ? apt.servers : []) {
    if (seen.has(s.id)) continue;
    rows.push({
      id: s.id,
      name: s.hostname || s.id,
      online: true,
      version: "",
      isHub: s.id === HUB_ID,
      updateOnly: false,
    });
  }
  rows.sort((a, b) =>
    a.isHub !== b.isHub
      ? a.isHub
        ? -1
        : 1
      : a.name.localeCompare(b.name),
  );
  return rows;
}

// aptCount is what an apply of this scope would upgrade on the server.
const aptCount = (s: AptServer | undefined, scope: "security" | "all") =>
  !s || !s.reporting || !s.supported
    ? 0
    : scope === "security"
      ? s.security
      : s.upgradable;

export function runMessage(
  t: ReturnType<typeof useT>,
  s: AptRunServer,
): string | undefined {
  if (!s.message && !s.code) return undefined;
  const key = `updates.apt.msg.${s.code ?? ""}`;
  return s.code && key in catalogs.en
    ? t(key as MessageKey, s.args ?? {})
    : s.message;
}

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
  const [lowerOk, setLowerOk] = useState<Set<string>>(new Set());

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
        <label className="update-check">
          <input
            type="checkbox"
            checked={allSelected}
            disabled={allIds.length === 0}
            onChange={() =>
              setSelected(allSelected ? new Set() : new Set(allIds))
            }
          />
          {t("updates.stack.selectAll")}
        </label>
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
              <label className="update-check update-select">
                <input
                  type="checkbox"
                  checked={selected.has(r.id)}
                  disabled={!r.online}
                  aria-label={t("updates.stack.select", { name: r.name })}
                  onChange={() => toggle(r.id)}
                />
                <span className="ws-section-title">{r.name}</span>
                {r.isHub && (
                  <span className="upd-pill ok">
                    {t("updates.stack.hubBadge")}
                  </span>
                )}
              </label>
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
                lowerOk={lowerOk.has(r.id)}
                onLowerOk={(v) =>
                  setLowerOk((cur) => {
                    const next = new Set(cur);
                    if (v) next.add(r.id);
                    else next.delete(r.id);
                    return next;
                  })
                }
                onUpdate={(lowers) => void meshRun(r.id, lowers)}
              />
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

export function AptCard({
  row,
  info,
  run,
  busy,
  onRefresh,
  onUpgrade,
}: {
  row: ServerRow;
  info: AptServer | undefined;
  run: AptRun | null;
  busy: boolean;
  onRefresh: () => void;
  onUpgrade: (scope: "security" | "all") => void;
}) {
  const t = useT();
  // ready is the server's packages when it reports them and has apt.
  const ready = info && info.reporting && info.supported ? info : null;
  const mine = run?.servers.find((s) => s.id === row.id);
  const working = run?.state === "running" && mine?.status === "running";
  const queued = run?.state === "running" && mine?.status === "pending";
  const failed = mine?.status === "failed";

  let pill: React.ReactNode;
  let desc: string;
  if (!info || !info.reporting) {
    pill = <span className="upd-pill ok">{t("updates.apt.pill.unknown")}</span>;
    desc = row.online ? t("updates.apt.desc.notReporting") : "";
  } else if (!ready) {
    pill = <span className="upd-pill ok">{t("updates.apt.pill.noApt")}</span>;
    desc = t("updates.apt.desc.noApt");
  } else {
    pill =
      ready.upgradable > 0 ? (
        <span className="upd-pill apt">
          {ready.upgradable === 1
            ? t("updates.apt.pill.one")
            : t("updates.apt.pill.many", { count: ready.upgradable })}
        </span>
      ) : (
        <span className="upd-pill ok">{t("updates.apt.pill.upToDate")}</span>
      );
    const parts: string[] = [];
    parts.push(
      ready.refreshed_at
        ? t("updates.apt.desc.refreshed", {
            ago: formatAgo(ready.refreshed_at, undefined, t),
          })
        : t("updates.apt.desc.never"),
    );
    if (ready.upgradable === 0) parts.push(t("updates.apt.desc.current"));
    else if (!ready.fresh) parts.push(t("updates.apt.desc.stale"));
    if (ready.reboot_required) parts.push(t("updates.apt.desc.reboot"));
    desc = parts.join(" ");
  }
  const canAct = row.online && ready !== null;
  const tags = ready?.packages ?? [];
  const [all, setAll] = useState(false);
  const shown = all ? tags : tags.slice(0, TAGS_SHOWN);

  return (
    <div className="update-card">
      <div className="update-card-head">
        <div>
          <div className="update-title-row">
            <span className="dot-indicator" style={{ background: "#06b6d4" }} />
            <span className="update-title">{t("updates.apt.title")}</span>
            {pill}
            {ready && ready.security > 0 && (
              <span className="upd-pill warn">
                {t("updates.apt.pill.security", { count: ready.security })}
              </span>
            )}
            {ready && ready.held > 0 && (
              <span className="upd-pill ok" title={t("updates.apt.heldTitle")}>
                {t("updates.apt.pill.held", { count: ready.held })}
              </span>
            )}
            {ready && ready.reboot_required && (
              <span className="upd-pill warn">
                {t("updates.apt.pill.reboot")}
              </span>
            )}
          </div>
          {desc && <p className="update-desc">{desc}</p>}
        </div>
        {canAct && ready && (
          <div className="update-card-actions">
            <Button
              className="update-run-btn apt-refresh"
              disabled={busy || working}
              onClick={onRefresh}
            >
              {working && run?.kind === "refresh"
                ? t("updates.apt.refreshing")
                : t("updates.apt.refresh")}
            </Button>
            {ready.upgradable > 0 && ready.fresh && (
              <Button
                className="update-run-btn apt"
                disabled={busy || working}
                onClick={() => onUpgrade("all")}
              >
                {t("updates.apt.upgrade", { count: ready.upgradable })}
              </Button>
            )}
            {ready.security > 0 &&
              ready.security < ready.upgradable &&
              ready.fresh && (
                <Button
                  className="update-run-btn apt-security"
                  disabled={busy || working}
                  onClick={() => onUpgrade("security")}
                >
                  {t("updates.apt.upgradeSecurity", { count: ready.security })}
                </Button>
              )}
          </div>
        )}
      </div>
      {shown.length > 0 && (
        <div
          className="pkg-tags"
          role="list"
          aria-label={t("updates.apt.packagesLabel", { name: row.name })}
        >
          {shown.map((p) => (
            <span
              key={p.name}
              role="listitem"
              className={p.security ? "pkg-tag security" : "pkg-tag"}
              title={t(p.security ? "updates.apt.tagSecurity" : "updates.apt.tag", {
                name: p.name,
                old: p.old_version,
                new: p.new_version,
              })}
            >
              {p.name}
            </span>
          ))}
          {ready && ready.upgradable > shown.length && (
            <Button
              className="pkg-tag pkg-more"
              onClick={() => setAll(true)}
              disabled={all || tags.length <= shown.length}
            >
              {t("updates.apt.more", { count: ready.upgradable - shown.length })}
            </Button>
          )}
        </div>
      )}
      {(working || queued) && (
        <div className="update-progress-box">
          <div className="update-progress-meta">
            <span>
              {t(
                run?.kind === "refresh"
                  ? "updates.apt.refreshing"
                  : "updates.apt.working",
              )}
            </span>
          </div>
          <div className="progress-track indeterminate">
            <div className="progress-fill" style={{ background: "#06b6d4" }} />
          </div>
        </div>
      )}
      {failed && mine && (
        <p role="alert" className="update-desc">
          {runMessage(t, mine)}
        </p>
      )}
    </div>
  );
}

export function MeshCard({
  row,
  status,
  rollout,
  busy,
  lowerOk,
  onLowerOk,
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
      {!row.isHub && <MeshProgress agentId={row.id} rollout={rollout} />}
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

function AptRunView({
  run,
  names,
  onStop,
  busy,
}: {
  run: AptRun;
  names: Record<string, string>;
  onStop: () => void;
  busy: boolean;
}) {
  const t = useT();
  const title =
    run.kind === "refresh"
      ? t("updates.apt.run.refresh")
      : run.scope === "security"
        ? t("updates.apt.run.applySecurity")
        : t("updates.apt.run.applyAll");
  return (
    <div role="group" aria-label={t("updates.apt.run.label")}>
      <Notice kind="success">
        <strong>{title}</strong>: {t(`updates.apt.run.${run.state}` as MessageKey)}
        {run.finished_at ? ` (${formatAgo(run.finished_at, undefined, t)})` : ""}
      </Notice>
      <ul>
        {run.servers.map((s) => {
          const message = runMessage(t, s);
          return (
            <li key={s.id}>
              {t(message ? "updates.apt.run.rowMessage" : "updates.apt.run.row", {
                name: names[s.id] || s.hostname || s.id,
                status: t(`updates.apt.status.${s.status}` as MessageKey),
                message: message ?? "",
              })}
            </li>
          );
        })}
      </ul>
      {run.state === "running" && (
        <p className="row-actions">
          <Button onClick={onStop} disabled={busy}>
            {t("updates.apt.stop")}
          </Button>
        </p>
      )}
    </div>
  );
}

// ApplyDialog is the confirmation of an apply: it names the servers, lists the
// packages the last reading says would be upgraded (the dry run), and blocks
// the button while a server's lists are older than the hub accepts.
export function ApplyDialog({
  scope,
  rows,
  maintenance,
  aptOf,
  busy,
  onCancel,
  onApply,
}: {
  scope: "security" | "all";
  maintenance: AptStatus["window"];
  rows: ServerRow[];
  aptOf: (id: string) => AptServer | undefined;
  busy: boolean;
  onCancel: () => void;
  onApply: (ids: string[]) => void;
}) {
  const t = useT();
  const usable = rows.filter((r) => {
    const s = aptOf(r.id);
    return r.online && s?.reporting && s.supported;
  });
  const work = usable.filter((r) => aptCount(aptOf(r.id), scope) > 0);
  const stale = work.filter((r) => !aptOf(r.id)?.fresh);
  const skipped = rows.length - usable.length;
  const ok = work.length > 0 && stale.length === 0;
  return (
    <DetailsDialog
      title={t(
        scope === "security"
          ? "updates.apt.confirm.titleSecurity"
          : "updates.apt.confirm.titleAll",
      )}
      onClose={onCancel}
      footer={
        <p className="row-actions">
          <Button
            disabled={busy || !ok}
            onClick={() => onApply(work.map((r) => r.id))}
          >
            {work.length === 1
              ? t("updates.apt.confirm.applyOne")
              : t("updates.apt.confirm.apply", { count: work.length })}
          </Button>
          <Button onClick={onCancel}>
            {t("updates.apt.confirm.cancel")}
          </Button>
        </p>
      }
    >
      <p>
        {work.length === 1
          ? t("updates.apt.confirm.introOne")
          : t("updates.apt.confirm.intro", { count: work.length })}
      </p>
      {maintenance && !maintenance.open && (
        <p role="status" className="note warn">
          {t("updates.apt.confirm.outsideWindow", {
            start: maintenance.start,
            end: maintenance.end,
          })}
        </p>
      )}
      {skipped > 0 && (
        <p className="muted">
          {t("updates.apt.confirm.skipped", { count: skipped })}
        </p>
      )}
      {usable.map((r) => {
        const info = aptOf(r.id);
        const list = (info?.packages ?? []).filter(
          (p) => scope === "all" || p.security,
        );
        const n = aptCount(info, scope);
        return (
          <div key={r.id}>
            <h4>{r.name}</h4>
            {n === 0 ? (
              <p className="muted">
                {t("updates.apt.confirm.nothing", { name: r.name })}
              </p>
            ) : (
              <>
                {!info?.fresh && (
                  <p role="alert" className="note warn">
                    {t("updates.apt.confirm.stale", { name: r.name })}
                  </p>
                )}
                <p className="muted">
                  {t("updates.apt.confirm.dryRun", { name: r.name })}
                </p>
                <ul className="apt-dry-run" aria-label={r.name}>
                  {list.slice(0, DIALOG_SHOWN).map((p) => (
                    <li key={p.name} className="mono">
                      {t("updates.apt.confirm.package", {
                        name: p.name,
                        old: p.old_version,
                        new: p.new_version,
                      })}
                      {p.security
                        ? ` (${t("updates.apt.confirm.security")})`
                        : ""}
                    </li>
                  ))}
                  {n > Math.min(list.length, DIALOG_SHOWN) && (
                    <li className="muted">
                      {t("updates.apt.more", {
                        count: n - Math.min(list.length, DIALOG_SHOWN),
                      })}
                    </li>
                  )}
                </ul>
              </>
            )}
          </div>
        );
      })}
    </DetailsDialog>
  );
}
