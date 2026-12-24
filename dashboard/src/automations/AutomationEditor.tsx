import { useState, type FormEvent } from "react";
import { dryRunAutomation } from "../api";
import {
  Availability,
  Button,
  DialogActions,
  EditorAside,
  EditorBar,
  EditorPanel,
  EditorShell,
  FactList,
  Field,
  FlowCanvas,
  FlowNode,
  FormGrid,
  Hint,
  Input,
  Notice,
  PageHeader,
  Select,
  StepCard,
} from "../components";
import { useT, type MessageKey } from "../i18n";
import { DryRunReport } from "./DryRunReport";
import { automationErrorText } from "./errors";
import {
  ACTIONS,
  ALERT_CONDITIONS,
  CONDITIONS,
  MAX_ITEMS,
  JOBS,
  POLICIES,
  REQUIRE_KINDS,
  TRIGGERS,
  TRIGGER_FAMILIES,
  actionOption,
  blankAction,
  blankRequire,
  defaultParam,
  dryRun,
  fromHubReport,
  needsStepUpPermissions,
  problems,
  triggerAvailable,
  type DryRun,
  type ActionDef,
  type Automation,
  type ConditionKind,
  type RequireDef,
  type TriggerKind,
} from "./model";
import { useNodes } from "./useNodes";

// Over 300 lines on purpose: one form over one draft: every step reads and edits it.

const FORM_ID = "automation-editor-form";

// The visual editor (V4 "Editor Visuale Automazioni"): the fields at the left, the flow at the
// right. It writes a version 1 definition (docs/automations-designer.md) saved to the hub.
// `error` is how the last save ended, when the hub refused it.
export function AutomationEditor({ draft: initial, isNew, busy, error, onSave, onCancel }: { draft: Automation; isNew: boolean; busy?: boolean; error?: string | null; onSave: (a: Automation) => void | Promise<void>; onCancel: () => void }) {
  const t = useT();
  const { agents, nodeName, words, options } = useNodes();
  const [d, setD] = useState<Automation>(initial);
  const [tried, setTried] = useState(false);
  // The last dry run, and the definition it was made from: an edit hides it.
  const [dry, setDry] = useState<{ def: Automation; report: DryRun; error?: string } | null>(null);
  const bad = problems(d);
  const err = (key: string, text: MessageKey) => (tried && bad.includes(key) ? t(text) : undefined);

  const setTrigger = (kind: TriggerKind) => setD({ ...d, trigger: { kind, param: defaultParam(kind) } });
  const setAction = (i: number, patch: Partial<ActionDef>) => setD({ ...d, actions: d.actions.map((x, j) => (j === i ? { ...x, ...patch } : x)) });
  const setRequire = (i: number, patch: Partial<RequireDef>) => setD({ ...d, requires: d.requires.map((x, j) => (j === i ? { ...x, ...patch } : x)) });
  const firstNode = agents?.[0]?.id ?? "local";

  const submit = (e: FormEvent) => {
    e.preventDefault();
    setTried(true);
    if (bad.length === 0) void onSave({ ...d, name: d.name.trim() });
  };

  // The hub takes the definition of the body, saved or not.
  const runDry = () => {
    const def = d;
    dryRunAutomation(def.id, def)
      .then((rep) => setDry({ def, report: fromHubReport(rep, words) }))
      .catch((err) => setDry({ def, report: dryRun(def, agents, words), error: automationErrorText(t, err) }));
  };

  const alertLabel = (id: string) => t(ALERT_CONDITIONS.find((c) => c.id === id)?.label ?? "automations.alertCondition.any");
  const triggerTitle = (() => {
    const label = t(TRIGGERS.find((x) => x.id === d.trigger.kind)!.label);
    if (d.trigger.kind === "alert.opened" || d.trigger.kind === "alert.resolved") return `${label} · ${alertLabel(d.trigger.param)}`;
    if (d.trigger.kind === "event.job_finished") return `${label} · ${t(JOBS.find((j) => j.id === d.trigger.param)?.label ?? "automations.job.any")}`;
    if (d.trigger.kind === "schedule.cron" || d.trigger.kind === "schedule.daily") return `${label} · ${d.trigger.param}`;
    return label;
  })();
  const conditionLabel = (() => {
    const label = t(CONDITIONS.find((c) => c.id === d.condition.kind)!.label);
    return d.condition.kind === "time_window" && d.condition.from && d.condition.to ? `${label} (${d.condition.from} - ${d.condition.to})` : label;
  })();
  const permissions = needsStepUpPermissions(d);

  return (
    <section aria-labelledby="automation-editor-heading">
      <PageHeader
        look="v4"
        id="automation-editor-heading"
        title={isNew ? t("automations.editor.newTitle") : t("automations.editor.editTitle")}
        subtitle={t("automations.editor.subtitle")}
        actions={
          <DialogActions flush>
            <Button variant="action" onClick={onCancel}>
              {t("automations.editor.cancel")}
            </Button>
            <Button variant="cta" type="submit" form={FORM_ID} busy={busy}>
              {t("automations.editor.save")}
            </Button>
          </DialogActions>
        }
      />
      {!isNew && initial.enabled && (
        <Notice kind="warn" box>
          {t("automations.editor.disablesWarning")}
        </Notice>
      )}
      {error && <Notice kind="error">{error}</Notice>}
      {tried && bad.length > 0 && <Notice kind="error">{t("automations.editor.problems")}</Notice>}
      <EditorShell id={FORM_ID} onSubmit={submit}>
        <EditorPanel>
          <Field label={t("automations.editor.name")} error={err("name", "automations.editor.err.name")}>
            <Input value={d.name} onChange={(e) => setD({ ...d, name: e.target.value })} maxLength={80} autoComplete="off" />
          </Field>
          <FormGrid>
            <Field label={t("automations.editor.trigger")}>
              <Select value={d.trigger.kind} onChange={(e) => setTrigger(e.target.value as TriggerKind)}>
                {TRIGGER_FAMILIES.map((f) => (
                  <optgroup key={f.id} label={t(f.label)}>
                    {TRIGGERS.filter((x) => x.family === f.id).map((x) => (
                      <option key={x.id} value={x.id}>
                        {t(x.label)}
                      </option>
                    ))}
                  </optgroup>
                ))}
              </Select>
            </Field>
            <Field label={t("automations.editor.node")}>
              <Select value={d.node} onChange={(e) => setD({ ...d, node: e.target.value })} options={[{ value: "all", label: t("automations.editor.allNodes") }, ...options(d.node)]} />
            </Field>
          </FormGrid>
          {!triggerAvailable(d.trigger.kind) && <Availability state="unavailable" reason={t("automations.triggerUnavailable")} />}
          {d.trigger.kind === "schedule.cron" && (
            <Field label={t("automations.editor.cron")} hint={t("automations.editor.cronHint")} error={err("cron", "automations.editor.err.cron")}>
              <Input mono value={d.trigger.param} onChange={(e) => setD({ ...d, trigger: { ...d.trigger, param: e.target.value } })} autoComplete="off" spellCheck={false} />
            </Field>
          )}
          {d.trigger.kind === "schedule.daily" && (
            <Field label={t("automations.editor.daily")} error={err("daily", "automations.editor.err.daily")}>
              <Input type="time" value={d.trigger.param} onChange={(e) => setD({ ...d, trigger: { ...d.trigger, param: e.target.value } })} />
            </Field>
          )}
          {(d.trigger.kind === "alert.opened" || d.trigger.kind === "alert.resolved") && (
            <Field label={t("automations.editor.alertCondition")}>
              <Select value={d.trigger.param} onChange={(e) => setD({ ...d, trigger: { ...d.trigger, param: e.target.value } })} options={ALERT_CONDITIONS.map((c) => ({ value: c.id, label: t(c.label) }))} />
            </Field>
          )}
          {d.trigger.kind === "event.job_finished" && (
            <Field label={t("automations.editor.job")}>
              <Select value={d.trigger.param} onChange={(e) => setD({ ...d, trigger: { ...d.trigger, param: e.target.value } })} options={JOBS.map((j) => ({ value: j.id, label: t(j.label) }))} />
            </Field>
          )}
          <Field label={t("automations.editor.condition")}>
            <Select
              value={d.condition.kind}
              onChange={(e) => {
                const kind = e.target.value as ConditionKind;
                setD({ ...d, condition: kind === "time_window" ? { kind, from: "08:00", to: "22:00" } : { kind } });
              }}
              options={CONDITIONS.map((c) => ({ value: c.id, label: t(c.label) }))}
            />
          </Field>
          {d.condition.kind === "time_window" && (
            <FormGrid>
              <Field label={t("automations.editor.from")} error={err("window", "automations.editor.err.window")}>
                <Input type="time" value={d.condition.from ?? ""} onChange={(e) => setD({ ...d, condition: { ...d.condition, from: e.target.value } })} />
              </Field>
              <Field label={t("automations.editor.to")}>
                <Input type="time" value={d.condition.to ?? ""} onChange={(e) => setD({ ...d, condition: { ...d.condition, to: e.target.value } })} />
              </Field>
            </FormGrid>
          )}

          <EditorBar
            label={t("automations.editor.requires")}
            action={
              <Button variant="action" disabled={d.requires.length >= MAX_ITEMS} onClick={() => setD({ ...d, requires: [...d.requires, blankRequire(firstNode)] })}>
                + {t("automations.editor.addRequire")}
              </Button>
            }
          />
          {d.requires.map((q, i) => (
            <StepCard
              key={i}
              label={t("automations.editor.requireStep", { n: i + 1 })}
              remove={
                <Button variant="action-danger" aria-label={t("automations.editor.removeRequire", { n: i + 1 })} onClick={() => setD({ ...d, requires: d.requires.filter((_, j) => j !== i) })}>
                  {t("automations.editor.remove")}
                </Button>
              }
            >
              <FormGrid>
                <Field label={t("automations.editor.requireNode")}>
                  <Select value={q.node} onChange={(e) => setRequire(i, { node: e.target.value })} options={options(q.node)} />
                </Field>
                <Field label={t("automations.editor.requireKind")}>
                  <Select value={q.kind} onChange={(e) => setRequire(i, { kind: e.target.value as RequireDef["kind"] })} options={REQUIRE_KINDS.map((k) => ({ value: k.id, label: t(k.label) }))} />
                </Field>
              </FormGrid>
              <Field label={t("automations.editor.requireName")} error={tried && !q.name.trim() ? t("automations.editor.err.requireName") : undefined}>
                <Input value={q.name} onChange={(e) => setRequire(i, { name: e.target.value })} maxLength={80} autoComplete="off" />
              </Field>
              <Field label={t("automations.editor.whenOff")} hint={t("automations.editor.whenOffHint")}>
                <Select value={q.whenOff} onChange={(e) => setRequire(i, { whenOff: e.target.value as RequireDef["whenOff"] })} options={POLICIES.map((p) => ({ value: p.id, label: t(p.label) }))} />
              </Field>
              {(q.kind === "container" || q.kind === "service") && <Hint>{t("automations.editor.requireUnchecked")}</Hint>}
            </StepCard>
          ))}

          <EditorBar
            label={t("automations.editor.actions")}
            action={
              <Button variant="action" disabled={d.actions.length >= MAX_ITEMS} onClick={() => setD({ ...d, actions: [...d.actions, blankAction()] })}>
                + {t("automations.editor.addAction")}
              </Button>
            }
          />
          {tried && d.actions.length === 0 && <Notice kind="error">{t("automations.editor.err.actions")}</Notice>}
          {tried && bad.includes("count") && <Notice kind="error">{t("automations.editor.err.count")}</Notice>}
          {tried && bad.includes("length") && <Notice kind="error">{t("automations.editor.err.length")}</Notice>}
          {d.actions.map((x, i) => {
            const o = actionOption(x.kind);
            return (
              <StepCard
                key={i}
                label={t("automations.editor.step", { n: i + 1 })}
                remove={
                  d.actions.length > 1 ? (
                    <Button variant="action-danger" aria-label={t("automations.editor.removeStep", { n: i + 1 })} onClick={() => setD({ ...d, actions: d.actions.filter((_, j) => j !== i) })}>
                      {t("automations.editor.remove")}
                    </Button>
                  ) : undefined
                }
              >
                <Select
                  aria-label={t("automations.editor.actionKind", { n: i + 1 })}
                  value={x.kind}
                  onChange={(e) => setAction(i, { kind: e.target.value as ActionDef["kind"], node: "", name: "" })}
                  options={ACTIONS.map((a) => ({ value: a.id, label: t(a.label) }))}
                />
                {(o.needsNode || o.needsName) && (
                  <FormGrid>
                    {o.needsNode && (
                      <Select
                        aria-label={t("automations.editor.actionNode", { n: i + 1 })}
                        value={x.node}
                        onChange={(e) => setAction(i, { node: e.target.value })}
                        options={[{ value: "", label: t("automations.editor.chooseNode") }, { value: "all", label: t("automations.editor.allNodes") }, ...options(x.node)]}
                      />
                    )}
                    {o.needsName && (
                      <Input
                        aria-label={t("automations.editor.actionName", { n: i + 1 })}
                        aria-invalid={tried && !x.name.trim() ? true : undefined}
                        placeholder={t("automations.requireKind.app")}
                        value={x.name}
                        onChange={(e) => setAction(i, { name: e.target.value })}
                        maxLength={80}
                        autoComplete="off"
                      />
                    )}
                  </FormGrid>
                )}
                <Input
                  aria-label={t("automations.editor.detail", { n: i + 1 })}
                  placeholder={t(x.kind === "notify" ? "automations.editor.messagePlaceholder" : "automations.editor.detailPlaceholder")}
                  aria-invalid={tried && x.kind === "notify" && !x.detail.trim() ? true : undefined}
                  value={x.detail}
                  onChange={(e) => setAction(i, { detail: e.target.value })}
                  maxLength={200}
                  autoComplete="off"
                />
                {tried && o.needsName && !x.name.trim() && <Notice kind="error">{t("automations.editor.err.appName")}</Notice>}
                {tried && o.needsNode && !x.node && <Notice kind="error">{t("automations.editor.err.actionNode")}</Notice>}
                {tried && x.kind === "notify" && !x.detail.trim() && <Notice kind="error">{t("automations.editor.err.message")}</Notice>}
                {o.permission && <Hint>{t("automations.editor.permission", { permission: o.permission })}</Hint>}
              </StepCard>
            );
          })}
        </EditorPanel>

        <EditorAside>
          <FlowCanvas label={t("automations.preview.label")}>
            <FlowNode variant="trigger" kind={t("automations.preview.trigger")} title={triggerTitle} detail={t("automations.preview.target", { node: nodeName(d.node), condition: conditionLabel })} mono />
            {d.requires.map((q, i) => (
              <FlowNode
                  key={`r${i}`}
                  joined
                  variant="requires"
                  kind={t("automations.preview.requires")}
                  title={`${t(`automations.requireKind.${q.kind}`)} ${q.name || "?"}`}
                  detail={`${nodeName(q.node)} · ${t(POLICIES.find((p) => p.id === q.whenOff)!.label)}`}
                />
            ))}
            {d.actions.map((x, i) => (
              <FlowNode
                  key={`a${i}`}
                  joined
                  variant="action"
                  kind={t("automations.preview.action")}
                  title={`${t(actionOption(x.kind).label)}${actionOption(x.kind).needsName && x.name ? ` · ${x.name}` : ""}`}
                  detail={x.detail || t("automations.preview.noDetail")}
                />
            ))}
          </FlowCanvas>

          <EditorPanel>
            <EditorBar
              label={t("automations.dry.title")}
              action={
                <Button variant="action" onClick={runDry}>
                  {t("automations.dry.run")}
                </Button>
              }
            />
            <Hint>{t("automations.dry.note")}</Hint>
            {dry?.def === d && <DryRunReport run={dry.report} error={dry.error} />}
          </EditorPanel>

          <EditorPanel>
            <EditorBar label={t("automations.gate.title")} />
            <FactList
              prose
              items={[
                { key: "status", name: t("automations.gate.status"), value: d.enabled ? t("automations.gate.statusEnabled") : t(triggerAvailable(d.trigger.kind) ? "automations.gate.statusDraft" : "automations.triggerUnavailable") },
                { key: "stepup", name: t("automations.gate.stepUp"), value: t("automations.gate.stepUpValue") },
                { key: "audit", name: t("automations.gate.audit"), value: t("automations.gate.auditValue") },
                { key: "perm", name: t("automations.gate.permissions"), value: permissions.length === 0 ? t("automations.gate.permissionsNone") : t("automations.gate.permissionsValue", { list: permissions.join(", ") }) },
              ]}
            />
          </EditorPanel>
        </EditorAside>
      </EditorShell>
    </section>
  );
}
