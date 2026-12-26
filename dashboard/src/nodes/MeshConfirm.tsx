import { useState } from "react";
import { displayName } from "../AgentList";
import type { RolloutStatus } from "../api";
import { Field, Notice, Select, Text } from "../components";
import { levelLowers, versionLabel } from "../format";
import { useT, type MessageKey } from "../i18n";
import { ApplyConfirm } from "../updates/ApplyConfirm";
import { LEVELS_DOC_URL } from "../updates/shared";
import { WaitingServers } from "../updates/WaitingServers";
import type { meshPlan } from "./bulkPlan";

export function MeshConfirm({
  plan,
  rollout,
  then,
  busy,
  onCancel,
  onStart,
}: {
  plan: ReturnType<typeof meshPlan>;
  rollout: RolloutStatus | null;
  then: boolean;
  busy: boolean;
  onCancel: () => void;
  onStart: (wave: number, lowers: boolean) => void;
}) {
  const t = useT();
  const [wave, setWave] = useState(1);
  const target = rollout?.target ?? "";
  const targetLevel = rollout?.target_level ?? "stable";
  const lowering = plan.take.filter((x) => x.from.lowers_level ?? (rollout ? levelLowers(x.from.from, rollout.target) : false));
  const lowerFrom = [...new Set(lowering.map((x) => versionLabel(x.from.from)))].join(", ");
  const toLevelName = t(`updates.channel.${targetLevel}` as MessageKey);
  const waiting = rollout?.waiting ?? [];
  const n = plan.take.length;
  return (
    <ApplyConfirm
      title={t("updates.rollout.confirmTitle", { target })}
      text={
        <>
          {t(n === 1 ? "updates.rollout.confirmOne" : "updates.rollout.confirmMany", { count: n, target, wave })}
          {then ? ` ${t("bulk.mesh.then")}` : ""}
        </>
      }
      lowerLabel={
        lowering.length > 0 ? (
          <>
            {t("updates.lower.serversConfirm")} ({lowerFrom} → {versionLabel(target)}){" "}
            <a href={LEVELS_DOC_URL} target="_blank" rel="noreferrer">
              {t("updates.lower.levelsLink")}
            </a>
          </>
        ) : undefined
      }
      busy={busy}
      onConfirm={(lowerOk) => onStart(wave, lowering.length > 0 && lowerOk)}
      onCancel={onCancel}
    >
      <ul aria-label={t("updates.rollout.behindLabel")}>
        {plan.take.map((x) => (
          <li key={x.agent.id}>{t("updates.rollout.runs", { name: displayName(x.agent), version: x.from.from })}</li>
        ))}
      </ul>
      {plan.skip.length > 0 && <Text as="p" tone="muted">{t("bulk.mesh.skipped", { count: plan.skip.length })}</Text>}
      {waiting.length > 0 && <WaitingServers waiting={waiting} />}
      {lowering.length > 0 && (
        <Notice kind="warn" look="note" role="alert" as="div" aria-label={t("updates.lower.label")}>
          <p>
            <strong>
              {t(lowering.length === 1 ? "updates.lower.serversOne" : "updates.lower.serversMany", { count: lowering.length, toLevel: toLevelName, versions: lowerFrom })}
            </strong>
          </p>
          <p>{t("updates.lower.serversMeaning", { toLevel: toLevelName })}</p>
        </Notice>
      )}
      {n > 1 && (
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
      )}
    </ApplyConfirm>
  );
}
