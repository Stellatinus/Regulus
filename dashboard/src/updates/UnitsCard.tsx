import { useState } from "react";
import { ApiError, repairAgentUnits, type Agent, type AgentUnits, type UnitProblem } from "../api";
import { Button, Notice, Text } from "../components";
import { catalogs, useT, type MessageKey } from "../i18n";
import { useSession } from "../session";
import { errorMessage } from "../useApiList";

// What the card says about a server's units (#643, #707, #791).
//   not_reported  the agent sent nothing: an older one. Never shown as ok.
//   unmanaged     the machine does not install its agent updates through
//                 systemd, so there was nothing to compare with.
//   ok            every unit Regulus expects is in place.
//   problems      some unit is missing, not active or different.
export type UnitsView = "not_reported" | "unmanaged" | "ok" | "problems";

export function unitsView(units: AgentUnits | undefined): UnitsView {
  if (!units) return "not_reported";
  if (!units.managed) return "unmanaged";
  return units.problems.length > 0 ? "problems" : "ok";
}

// How long the result of a repair is shown.
const RECENT_MS = 10 * 60 * 1000;

const REPO = "https://github.com/Stellatinus/Regulus/releases/download";

// unitFix is the command that fixes a unit, by what is wrong with it. A missing
// unit that host-sync writes needs `sudo regulus host-sync`; one that is
// installed and not active needs systemd; what no repair can do (a unit that
// differs, or one of the agent's own that is missing) needs the installer once,
// at the version the agent runs: its units are the ones of that version. The
// installer wants the options Servers, Add a server shows, and an agent that is
// already enrolled keeps its certificate (docs/updates.md).
export function unitFix(p: UnitProblem, version: string): { kind: "hostSync" | "inactive" | "reinstall"; command: string } {
  if (p.status === "inactive") {
    return { kind: "inactive", command: `sudo systemctl enable --now ${p.name}` };
  }
  if (p.fixable) return { kind: "hostSync", command: "sudo regulus host-sync" };
  const v = version || "VERSION";
  return {
    kind: "reinstall",
    command: `curl -fsSLO ${REPO}/v${v}/install.sh && sh install.sh --version ${v} --role agent --hub HOST:PORT --token TOKEN --ca-fingerprint sha256:FINGERPRINT`,
  };
}

// UnitsCard is a server's Regulus units as the agent reported them: which are
// not in place, what each is needed for, the command that fixes it, and a
// Repair button for the ones the update helper can create. One component for
// both places: the node window (every state is drawn) and the Updates page
// (`hideOk`: a server where everything is in place is not listed).
export function UnitsCard({
  agent,
  canRepair,
  hideOk,
  onRequested,
}: {
  agent: Agent;
  canRepair: boolean;
  hideOk?: boolean;
  onRequested?: () => void;
}) {
  const t = useT();
  const expired = useSession()?.expired;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [requested, setRequested] = useState(false);
  const units = agent.units;
  const view = unitsView(units);
  const name = agent.name || agent.hostname || agent.id;
  if (hideOk && view === "ok") return null;
  const problems = units?.problems ?? [];
  const fixable = problems.filter((p) => p.fixable);
  // The helper keeps the result of its last repair; one from long ago says
  // nothing about now.
  const last = units?.repair;
  // It is judged against the time of the report that carried it, not the clock:
  // the units are sent when they change, and the result with them.
  const repair = last && (last.state === "queued" || Date.parse(units?.at ?? last.at) - Date.parse(last.at) < RECENT_MS) ? last : undefined;
  const waiting = busy || repair?.state === "queued";

  const send = async (ids: string[]) => {
    setError("");
    setBusy(true);
    try {
      await repairAgentUnits(agent.id, ids);
      setRequested(true);
      onRequested?.();
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) expired?.();
      else setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  let pill: string;
  let pillClass = "upd-pill ok";
  let desc: string;
  switch (view) {
    case "not_reported":
      pill = t("updates.units.pill.notReported");
      desc = t("updates.units.desc.notReported");
      break;
    case "unmanaged":
      pill = t("updates.units.pill.unmanaged");
      desc = t("updates.units.desc.unmanaged");
      break;
    case "ok":
      pill = t("updates.units.pill.ok");
      desc = t("updates.units.desc.ok");
      break;
    default:
      pill = problems.length === 1 ? t("updates.units.pill.one") : t("updates.units.pill.many", { count: problems.length });
      pillClass = "upd-pill warn";
      desc = t("updates.units.desc.problems");
  }
  const word = (prefix: string, value: string | undefined) => {
    if (!value) return "";
    const key = `${prefix}.${value}`;
    return key in catalogs.en ? t(key as MessageKey) : value;
  };

  return (
    <div className="update-card" role="group" aria-label={t("updates.units.label", { name })}>
      <div className="update-card-head">
        <div>
          <div className="update-title-row">
            <span className="update-title">{t("updates.units.title")}</span>
            <span className={pillClass}>{pill}</span>
          </div>
          <p className="update-desc">{desc}</p>
        </div>
        {canRepair && fixable.length > 1 && (
          <span className="update-card-actions">
            <Button disabled={waiting} onClick={() => void send(fixable.map((p) => p.id))}>
              {t("updates.units.repairAll")}
            </Button>
          </span>
        )}
      </div>
      {problems.length > 0 && (
        <ul className="host-items">
          {problems.map((p) => {
            const fix = unitFix(p, agent.version);
            return (
              <li key={p.id}>
                <span>
                  <code>{p.name}</code>:{" "}
                  {word("updates.host.status", p.status)}.
                  {p.feature ? ` ${t("updates.units.needed", { feature: word("updates.units.feature", p.feature) })}` : ""}
                </span>{" "}
                {canRepair && p.fixable && (
                  <Button
                    disabled={waiting}
                    aria-label={t("updates.units.repairOne", { name: p.name })}
                    onClick={() => void send([p.id])}
                  >
                    {t("updates.units.repair")}
                  </Button>
                )}
                <Text as="p" tone="muted">{t(`updates.units.fix.${fix.kind}` as MessageKey)}</Text>
                <pre className="notes">{fix.command}</pre>
              </li>
            );
          })}
        </ul>
      )}
      {canRepair && fixable.length > 0 && <Text as="p" tone="muted">{t("updates.units.repairNote")}</Text>}
      {error && <Notice kind="error">{error}</Notice>}
      {repair?.state === "queued" ? (
        <Notice kind="success">{t("updates.units.repairing")}</Notice>
      ) : (
        requested &&
        repair?.state !== "failed" &&
        problems.length > 0 && <Notice kind="success">{t("updates.units.requested")}</Notice>
      )}
      {repair?.state === "done" && (repair.changes?.length ?? 0) > 0 && (
        <>
          <Notice kind="success">{t("updates.units.repaired")}</Notice>
          <pre className="notes">{(repair.changes ?? []).join("\n")}</pre>
        </>
      )}
      {repair?.state === "failed" && <Notice kind="error">{t("updates.units.repairFailed", { error: repair.error ?? "" })}</Notice>}
    </div>
  );
}
