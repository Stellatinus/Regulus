import { useCallback, useEffect, useState } from "react";
import {
  ApiError,
  createAutomation,
  deleteAutomation,
  disableAutomation,
  dryRunAutomation,
  enableAutomation,
  fetchAutomationRuns,
  fetchAutomations,
  updateAutomation,
  type AutomationRecord,
  type AutomationRun,
} from "./api";
import { AutomationEditor } from "./automations/AutomationEditor";
import { DryRunReport } from "./automations/DryRunReport";
import { automationErrorText } from "./automations/errors";
import { RunHistory } from "./automations/RunHistory";
import {
  ACTIONS,
  ALERT_CONDITIONS,
  JOBS,
  TRIGGERS,
  actionOption,
  blankAutomation,
  dryRun,
  fromHubReport,
  loadAutomations,
  needsStepUpPermissions,
  normalizeAutomation,
  saveAutomations,
  triggerAvailable,
  type Automation,
  type DryRun,
} from "./automations/model";
import { useNodes } from "./automations/useNodes";
import { useT } from "./i18n";
import { useCan } from "./session";
import {
  Availability,
  Button,
  ConfirmButton,
  Dialog,
  DialogActions,
  EmptyState,
  FactList,
  FlowArrow,
  FlowCard,
  FlowChip,
  FlowList,
  FlowStrip,
  Notice,
  PageHeader,
  StatusBadge,
  Switch,
  icons,
} from "./components";

export { loadAutomations };

// The automation designer (design system V4, "Automazioni Mesh"): reads and
// writes version 1 definitions on the hub (/api/automations), enables with
// step-up, runs hub dry-run, and shows bounded run history (#1172, #476).
export function AutomationsPage() {
  const t = useT();
  const canManage = useCan("automations.manage");
  const { agents, nodeName, words } = useNodes();
  const [records, setRecords] = useState<AutomationRecord<Automation>[]>([]);
  // Per automation: missing while it is being read, null when it never ran.
  const [lastRuns, setLastRuns] = useState<Record<string, AutomationRun | null | "unavailable">>({});
  const [localDrafts, setLocalDrafts] = useState<Automation[]>(loadAutomations);
  // True once the hub has answered with the list: before that, "none" is not known.
  const [loaded, setLoaded] = useState(false);
  const [errMsg, setErrMsg] = useState<string | null>(null);
  // `local` marks a draft of this browser being saved to the hub.
  const [editing, setEditing] = useState<{ draft: Automation; isNew: boolean; local?: boolean } | null>(null);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [importing, setImporting] = useState(false);
  const [dry, setDry] = useState<{ item: Automation; report: DryRun; error?: string } | null>(null);
  const [runsFor, setRunsFor] = useState<{ item: Automation; runs: AutomationRun[] } | null>(null);
  const [confirmEnable, setConfirmEnable] = useState<AutomationRecord<Automation> | null>(null);

  const applyList = useCallback(async (list: AutomationRecord<Automation>[], signal?: AbortSignal) => {
    setRecords(list.map((r) => ({ ...r, definition: normalizeAutomation(r.definition) })));
    setLoaded(true);
    setErrMsg(null);
    const latest: Record<string, AutomationRun | null | "unavailable"> = {};
    await Promise.all(
      list.map(async (r) => {
        try {
          const rr = await fetchAutomationRuns(r.definition.id, signal);
          latest[r.definition.id] = rr.runs?.[0] ?? null;
        } catch {
          latest[r.definition.id] = "unavailable";
        }
      }),
    );
    setLastRuns(latest);
  }, []);

  const load = useCallback(
    async (signal?: AbortSignal) => {
      try {
        const res = await fetchAutomations<Automation>(signal);
        await applyList(res.automations ?? [], signal);
      } catch (err) {
        if ((err as Error).name !== "AbortError") {
          setErrMsg(automationErrorText(t, err));
        }
      }
    },
    [applyList, t],
  );

  useEffect(() => {
    const ac = new AbortController();
    fetchAutomations<Automation>(ac.signal)
      .then((res) => applyList(res.automations ?? [], ac.signal))
      .catch((err) => {
        if ((err as Error).name !== "AbortError") {
          setErrMsg(automationErrorText(t, err));
        }
      });
    return () => ac.abort();
  }, [applyList, t]);

  const keepDrafts = (drafts: Automation[]) => {
    saveAutomations(drafts);
    setLocalDrafts(drafts);
  };

  // Each draft on its own: what the hub already has counts as imported, what it refuses
  // stays in this browser.
  const importLocalDrafts = async () => {
    setImporting(true);
    setErrMsg(null);
    const left: Automation[] = [];
    let failure: string | null = null;
    for (const d of localDrafts) {
      try {
        await createAutomation({ ...d, enabled: false });
      } catch (err) {
        if (err instanceof ApiError && err.code === "automation_exists") continue;
        left.push(d);
        failure = automationErrorText(t, err);
      }
    }
    keepDrafts(left);
    await load();
    if (failure !== null) setErrMsg(t("automations.import.failed", { count: left.length, error: failure }));
    setImporting(false);
  };

  const openEditor = (next: { draft: Automation; isNew: boolean; local?: boolean }) => {
    setSaveError(null);
    setEditing(next);
  };

  const handleSave = async (a: Automation) => {
    setSaving(true);
    setSaveError(null);
    try {
      if (editing?.isNew) {
        await createAutomation(a);
      } else {
        await updateAutomation(a.id, a);
      }
      if (editing?.local) keepDrafts(localDrafts.filter((x) => x.id !== a.id));
      setEditing(null);
      await load();
    } catch (err) {
      setSaveError(automationErrorText(t, err));
    } finally {
      setSaving(false);
    }
  };

  // One action on a saved automation, then the list again, also after a refusal: it may be
  // because the automation changed.
  const act = async (run: () => Promise<unknown>) => {
    setErrMsg(null);
    let failure: string | null = null;
    try {
      await run();
    } catch (err) {
      failure = automationErrorText(t, err);
    }
    await load();
    if (failure !== null) setErrMsg(failure);
  };

  const handleToggle = (rec: AutomationRecord<Automation>, next: boolean) => {
    if (next) setConfirmEnable(rec);
    else void act(() => disableAutomation(rec.definition.id));
  };

  const confirmEnableNow = () => {
    if (!confirmEnable) return;
    const target = confirmEnable;
    setConfirmEnable(null);
    void act(() => enableAutomation(target.definition.id, target.updated_at));
  };

  const openDryRun = async (a: Automation) => {
    try {
      const report = await dryRunAutomation(a.id);
      setDry({ item: a, report: fromHubReport(report, words) });
    } catch (err) {
      setDry({ item: a, report: dryRun(a, agents, words), error: automationErrorText(t, err) });
    }
  };

  const openRuns = async (a: Automation) => {
    setErrMsg(null);
    try {
      const res = await fetchAutomationRuns(a.id);
      setRunsFor({ item: a, runs: res.runs ?? [] });
    } catch (err) {
      setErrMsg(automationErrorText(t, err));
    }
  };

  if (editing) {
    return (
      <AutomationEditor
        draft={editing.draft}
        isNew={editing.isNew}
        busy={saving}
        error={saveError}
        onCancel={() => setEditing(null)}
        onSave={handleSave}
      />
    );
  }

  // A kind that this release does not know is shown as it is (UPD-4).
  const triggerLabel = (a: Automation) => {
    const known = TRIGGERS.find((x) => x.id === a.trigger.kind);
    const label = known ? t(known.label) : a.trigger.kind;
    if (a.trigger.kind === "alert.opened" || a.trigger.kind === "alert.resolved") return `${label} · ${t(ALERT_CONDITIONS.find((c) => c.id === a.trigger.param)?.label ?? "automations.alertCondition.any")}`;
    if (a.trigger.kind === "event.job_finished") return `${label} · ${t(JOBS.find((j) => j.id === a.trigger.param)?.label ?? "automations.job.any")}`;
    return a.trigger.kind === "schedule.cron" || a.trigger.kind === "schedule.daily" ? `${label} · ${a.trigger.param}` : label;
  };

  const actionLabel = (kind: string) => {
    const known = ACTIONS.find((o) => o.id === kind);
    return known ? t(known.label) : kind;
  };

  const lastRunText = (id: string) => {
    const r = lastRuns[id];
    if (r === undefined) return t("automations.lastRunLoading");
    if (r === "unavailable") return t("automations.lastRunUnavailable");
    if (r === null) return t("automations.lastRunNever");
    const outcome = t(`automations.outcome.${r.outcome}`);
    const time = new Date(r.started_at).toLocaleString();
    return t("automations.lastRunAt", { outcome, time });
  };

  return (
    <section aria-labelledby="automations-heading">
      <PageHeader
        look="v4"
        id="automations-heading"
        title={t("automations.title")}
        subtitle={t("automations.subtitle")}
        actions={
          canManage ? (
            <Button variant="cta" onClick={() => openEditor({ draft: blankAutomation(t("automations.editor.defaultName")), isNew: true })}>
              + {t("automations.new")}
            </Button>
          ) : undefined
        }
      />
      {errMsg && <Notice kind="error">{errMsg}</Notice>}
      {localDrafts.length > 0 && canManage && (
        <Notice kind="info" box>
          {t("automations.import.notice", { count: localDrafts.length })}
          <DialogActions>
            <Button variant="action" busy={importing} onClick={() => void importLocalDrafts()}>
              {t("automations.import.action")}
            </Button>
            {localDrafts.map((d) => (
              <Button key={d.id} variant="action" disabled={importing} onClick={() => openEditor({ draft: structuredClone(d), isNew: true, local: true })}>
                {t("automations.import.review", { name: d.name || t("automations.untitled") })}
              </Button>
            ))}
            <ConfirmButton
              danger={false}
              className="action-btn rose"
              disabled={importing}
              label={t("automations.import.dismiss")}
              message={t("automations.import.dismissConfirm", { count: localDrafts.length })}
              confirmLabel={t("automations.import.dismissYes")}
              onConfirm={() => keepDrafts([])}
            />
          </DialogActions>
        </Notice>
      )}
      {!loaded ? null : records.length === 0 ? (
        <EmptyState icon={icons.automations} title={t("automations.empty.title")}>
          {t("automations.empty.body")}
        </EmptyState>
      ) : (
        <FlowList>
          {records.map((rec) => {
            const a = rec.definition;
            const name = a.name || t("automations.untitled");
            return (
              <FlowCard
                key={a.id}
                label={name}
                title={name}
                paused={!a.enabled}
                badge={<StatusBadge variant="pill" tone={a.enabled ? "ok" : "neutral"}>{a.enabled ? t("automations.status.enabled") : t("automations.status.draft")}</StatusBadge>}
                meta={lastRunText(a.id)}
                actions={
                  <>
                    <Button variant="action" aria-label={t("automations.dryRunName", { name })} onClick={() => void openDryRun(a)}>
                      {t("automations.dryRun")}
                    </Button>
                    <Button variant="action" aria-label={t("automations.runsName", { name })} onClick={() => void openRuns(a)}>
                      {t("automations.runs")}
                    </Button>
                    {canManage && (
                      <>
                        <Button variant="action" aria-label={t("automations.editName", { name })} onClick={() => openEditor({ draft: structuredClone(a), isNew: false })}>
                          {t("automations.edit")}
                        </Button>
                        <ConfirmButton
                          danger={false}
                          className="action-btn rose"
                          label={t("automations.deleteName", { name })}
                          icon={t("automations.delete")}
                          message={t("automations.deleteConfirm", { name })}
                          confirmLabel={t("automations.deleteYes")}
                          onConfirm={() => void act(() => deleteAutomation(a.id))}
                        />
                      </>
                    )}
                    {canManage && <Switch tone="ok" id={`automation-enabled-${a.id}`} label={t("automations.enable", { name })} checked={a.enabled} disabled={!a.enabled && !triggerAvailable(a.trigger.kind)} title={!a.enabled && !triggerAvailable(a.trigger.kind) ? t("automations.triggerUnavailable") : undefined} onChange={(checked) => handleToggle(rec, checked)} />}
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
                      {actionLabel(x.kind)}
                      {actionOption(x.kind).needsName && x.name ? ` · ${x.name}` : ""}
                    </FlowChip>
                  ))}
                </FlowStrip>
                {!triggerAvailable(a.trigger.kind) && <Availability state="unavailable" inline reason={t("automations.triggerUnavailable")} />}
              </FlowCard>
            );
          })}
        </FlowList>
      )}
      {dry && (
        <Dialog title={t("automations.dryRunName", { name: dry.item.name || t("automations.untitled") })} description={t("automations.dry.note")} onClose={() => setDry(null)} footer={<Button onClick={() => setDry(null)}>{t("ui.close")}</Button>}>
          <DryRunReport run={dry.report} error={dry.error} />
        </Dialog>
      )}
      {runsFor && (
        <Dialog title={t("automations.runsName", { name: runsFor.item.name || t("automations.untitled") })} description={t("automations.runs.bound")} onClose={() => setRunsFor(null)} footer={<Button onClick={() => setRunsFor(null)}>{t("ui.close")}</Button>}>
          <RunHistory runs={runsFor.runs} nodeName={nodeName} />
        </Dialog>
      )}
      {confirmEnable && (
        <Dialog
          title={t("automations.enableConfirm.title", { name: confirmEnable.definition.name || t("automations.untitled") })}
          description={confirmEnable.owner ? t("automations.enableConfirm.body", { owner: confirmEnable.owner }) : t("automations.enableConfirm.bodyNoOwner")}
          onClose={() => setConfirmEnable(null)}
          cancelLabel={t("automations.editor.cancel")}
          submitLabel={t("automations.enableConfirm.confirm")}
          submitVariant="cta"
          onConfirm={confirmEnableNow}
        >
          {/* What it touches, for the approval (ECO-4): the trigger, then the steps in order. */}
          <FactList
            prose
            items={[
              { key: "trigger", name: t("automations.preview.trigger"), value: triggerLabel(confirmEnable.definition) },
              ...dryRun(confirmEnable.definition, agents, words).plan.map((line, i) => ({ key: `step-${i}`, name: t("automations.enableConfirm.step", { n: i + 1 }), value: t(line.key, line.args) })),
              {
                key: "perm",
                name: t("automations.gate.permissions"),
                value: needsStepUpPermissions(confirmEnable.definition).join(", ") || t("automations.gate.permissionsNone"),
              },
            ]}
          />
        </Dialog>
      )}
    </section>
  );
}
