import { useState } from "react";
import { AutomationEditor } from "./automations/AutomationEditor";
import { DryRunReport } from "./automations/DryRunReport";
import { ACTIONS, ALERT_CONDITIONS, JOBS, TRIGGERS, actionOption, blankAutomation, dryRun, loadAutomations, saveAutomations, type Automation } from "./automations/model";
import { useNodes } from "./automations/useNodes";
import { useT } from "./i18n";
import { Button, ConfirmButton, Dialog, EmptyState, FlowArrow, FlowCard, FlowChip, FlowList, FlowStrip, Notice, PageHeader, StatusBadge, Switch, Tag, icons } from "./components";

export { loadAutomations };

// The automation designer (design system V4, "Automazioni Mesh"): a list of automations and a
// visual editor. Automations are a plugin that does not exist yet (#476): what is saved here is a
// draft kept in this browser, it cannot be enabled and it does not run, and the page says so.
// The model it writes, the v1 trigger families and the dry run are in docs/automations-designer.md.

export function AutomationsPage() {
  const t = useT();
  const { agents, nodeName, words } = useNodes();
  const [list, setList] = useState<Automation[]>(loadAutomations);
  // The draft being edited, and whether it is a new one.
  const [editing, setEditing] = useState<{ draft: Automation; isNew: boolean } | null>(null);
  // The automation a dry run is shown for.
  const [dry, setDry] = useState<Automation | null>(null);

  const commit = (next: Automation[]) => {
    setList(next);
    saveAutomations(next);
  };

  if (editing) {
    return (
      <AutomationEditor
        draft={editing.draft}
        isNew={editing.isNew}
        onCancel={() => setEditing(null)}
        onSave={(a) => {
          commit(editing.isNew ? [a, ...list] : list.map((x) => (x.id === a.id ? a : x)));
          setEditing(null);
        }}
      />
    );
  }

  const triggerLabel = (a: Automation) => {
    const label = t(TRIGGERS.find((x) => x.id === a.trigger.kind)!.label);
    if (a.trigger.kind === "alert.opened" || a.trigger.kind === "alert.resolved") return `${label} · ${t(ALERT_CONDITIONS.find((c) => c.id === a.trigger.param)?.label ?? "automations.alertCondition.any")}`;
    if (a.trigger.kind === "event.job_finished") return `${label} · ${t(JOBS.find((j) => j.id === a.trigger.param)?.label ?? "automations.job.any")}`;
    return a.trigger.kind === "schedule.cron" || a.trigger.kind === "schedule.daily" ? `${label} · ${a.trigger.param}` : label;
  };

  return (
    <section aria-labelledby="automations-heading">
      <PageHeader
        look="v4"
        id="automations-heading"
        title={
          <>
            {t("automations.title")}{" "}
            <Tag variant="soon" title={t("automations.alphaHover")}>
              {t("automations.alpha")}
            </Tag>
          </>
        }
        subtitle={t("automations.subtitle")}
        actions={
          <Button variant="cta" onClick={() => setEditing({ draft: blankAutomation(t("automations.editor.defaultName")), isNew: true })}>
            + {t("automations.new")}
          </Button>
        }
      />
      <Notice kind="warn" box>
        {t("automations.draftNotice")}
      </Notice>
      {list.length === 0 ? (
        <EmptyState icon={icons.automations} title={t("automations.empty.title")}>
          {t("automations.empty.body")}
        </EmptyState>
      ) : (
        <FlowList>
          {list.map((a) => {
            const name = a.name || t("automations.untitled");
            return (
              <FlowCard
                key={a.id}
                label={name}
                title={name}
                badge={<StatusBadge variant="soft">{t("automations.source.draft")}</StatusBadge>}
                meta={t("automations.lastRun")}
                actions={
                  <>
                    <Button variant="action" aria-label={t("automations.dryRunName", { name })} onClick={() => setDry(a)}>
                      {t("automations.dryRun")}
                    </Button>
                    <Button variant="action" aria-label={t("automations.editName", { name })} onClick={() => setEditing({ draft: structuredClone(a), isNew: false })}>
                      {t("automations.edit")}
                    </Button>
                    <ConfirmButton
                      danger={false}
                      className="action-btn rose"
                      label={t("automations.deleteName", { name })}
                      icon={t("automations.delete")}
                      message={t("automations.deleteConfirm", { name })}
                      confirmLabel={t("automations.deleteYes")}
                      onConfirm={() => commit(list.filter((x) => x.id !== a.id))}
                    />
                    <Switch tone="ok" id={`automation-enabled-${a.id}`} label={t("automations.enable", { name })} checked={false} disabled title={t("automations.enableLocked")} onChange={() => undefined} />
                  </>
                }
              >
                <FlowStrip>
                  <FlowChip variant="trigger">⚡ {triggerLabel(a)}</FlowChip>
                  <FlowArrow />
                  {a.requires.map((q, i) => (
                    <FlowChip key={`r${i}`} variant="requires">
                      {t(`automations.requireKind.${q.kind}`)} · {q.name} · {nodeName(q.node)}
                    </FlowChip>
                  ))}
                  {a.actions.map((x, i) => (
                    <FlowChip key={`a${i}`} variant="action">
                      {t(ACTIONS.find((o) => o.id === x.kind)!.label)}
                      {actionOption(x.kind).needsName && x.name ? ` · ${x.name}` : ""}
                    </FlowChip>
                  ))}
                </FlowStrip>
              </FlowCard>
            );
          })}
        </FlowList>
      )}
      {dry && (
        <Dialog title={t("automations.dryRunName", { name: dry.name || t("automations.untitled") })} description={t("automations.dry.note")} onClose={() => setDry(null)} footer={<Button onClick={() => setDry(null)}>{t("ui.close")}</Button>}>
          <DryRunReport run={dryRun(dry, agents, words)} />
        </Dialog>
      )}
    </section>
  );
}
