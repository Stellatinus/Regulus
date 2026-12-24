import { useCallback, useEffect, useState } from "react";
import {
  apiErrorText,
  createAutomation,
  deleteAutomation,
  disableAutomation,
  dryRunAutomation,
  enableAutomation,
  fetchAutomationRuns,
  fetchAutomations,
  updateAutomation,
  type AutomationDryRunReport,
  type AutomationRecord,
  type AutomationRun,
} from "./api";
import { AutomationEditor } from "./automations/AutomationEditor";
import { DryRunReport } from "./automations/DryRunReport";
import {
  ACTIONS,
  ALERT_CONDITIONS,
  JOBS,
  TRIGGERS,
  actionOption,
  blankAutomation,
  dryRun,
  loadAutomations,
  needsStepUpPermissions,
  saveAutomations,
  type Automation,
} from "./automations/model";
import { useNodes } from "./automations/useNodes";
import { useT } from "./i18n";
import { useCan } from "./session";
import {
  Button,
  ConfirmButton,
  Dialog,
  DialogActions,
  EmptyState,
  FlowArrow,
  FlowCard,
  FlowChip,
  FlowList,
  FlowStrip,
  Hint,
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
  const [lastRuns, setLastRuns] = useState<Record<string, AutomationRun | null>>({});
  const [localDrafts, setLocalDrafts] = useState<Automation[]>(loadAutomations);
  const [loading, setLoading] = useState(true);
  const [errMsg, setErrMsg] = useState<string | null>(null);
  const [editing, setEditing] = useState<{ draft: Automation; isNew: boolean } | null>(null);
  const [dry, setDry] = useState<{ item: Automation; report: AutomationDryRunReport } | null>(null);
  const [runsFor, setRunsFor] = useState<{ item: Automation; runs: AutomationRun[] } | null>(null);
  const [confirmEnable, setConfirmEnable] = useState<Automation | null>(null);

  const applyList = useCallback(async (list: AutomationRecord<Automation>[], signal?: AbortSignal) => {
    setRecords(list);
    setErrMsg(null);
    const latest: Record<string, AutomationRun | null> = {};
    await Promise.all(
      list.map(async (r) => {
        try {
          const rr = await fetchAutomationRuns(r.definition.id, signal);
          latest[r.definition.id] = rr.runs?.[0] ?? null;
        } catch {
          latest[r.definition.id] = null;
        }
      }),
    );
    setLastRuns(latest);
  }, []);

  const load = useCallback(async (signal?: AbortSignal) => {
    try {
      const res = await fetchAutomations<Automation>(signal);
      await applyList(res.automations ?? [], signal);
    } catch (err) {
      if ((err as Error).name !== "AbortError") {
        setErrMsg(apiErrorText(t, err));
      }
    } finally {
      setLoading(false);
    }
  }, [applyList, t]);

  useEffect(() => {
    const ac = new AbortController();
    fetchAutomations<Automation>(ac.signal)
      .then((res) => applyList(res.automations ?? [], ac.signal))
      .catch((err) => {
        if ((err as Error).name !== "AbortError") {
          setErrMsg(apiErrorText(t, err));
        }
      })
      .finally(() => setLoading(false));
    return () => ac.abort();
  }, [applyList, t]);

  const importLocalDrafts = async () => {
    try {
      for (const d of localDrafts) {
        await createAutomation({ ...d, enabled: false });
      }
      saveAutomations([]);
      setLocalDrafts([]);
      await load();
    } catch (err) {
      setErrMsg(apiErrorText(t, err));
    }
  };

  const dismissLocalDrafts = () => {
    saveAutomations([]);
    setLocalDrafts([]);
  };

  const handleSave = async (a: Automation) => {
    try {
      if (editing?.isNew) {
        await createAutomation(a);
      } else {
        await updateAutomation(a.id, a);
      }
      setEditing(null);
      await load();
    } catch (err) {
      setErrMsg(apiErrorText(t, err));
    }
  };

  const handleDelete = async (id: string) => {
    try {
      await deleteAutomation(id);
      await load();
    } catch (err) {
      setErrMsg(apiErrorText(t, err));
    }
  };

  const handleToggle = async (a: Automation, next: boolean) => {
    if (next) {
      setConfirmEnable(a);
      return;
    }
    try {
      await disableAutomation(a.id);
      await load();
    } catch (err) {
      setErrMsg(apiErrorText(t, err));
    }
  };

  const confirmEnableNow = async () => {
    if (!confirmEnable) return;
    const target = confirmEnable;
    setConfirmEnable(null);
    try {
      await enableAutomation(target.id);
      await load();
    } catch (err) {
      setErrMsg(apiErrorText(t, err));
    }
  };

  const openDryRun = async (a: Automation) => {
    try {
      const report = await dryRunAutomation(a.id);
      setDry({ item: a, report });
    } catch {
      setDry({ item: a, report: dryRun(a, agents, words) as unknown as AutomationDryRunReport });
    }
  };

  const openRuns = async (a: Automation) => {
    try {
      const res = await fetchAutomationRuns(a.id);
      setRunsFor({ item: a, runs: res.runs ?? [] });
    } catch (err) {
      setErrMsg(apiErrorText(t, err));
    }
  };

  if (editing) {
    return (
      <AutomationEditor
        draft={editing.draft}
        isNew={editing.isNew}
        onCancel={() => setEditing(null)}
        onSave={handleSave}
      />
    );
  }

  const triggerLabel = (a: Automation) => {
    const label = t(TRIGGERS.find((x) => x.id === a.trigger.kind)!.label);
    if (a.trigger.kind === "alert.opened" || a.trigger.kind === "alert.resolved") return `${label} · ${t(ALERT_CONDITIONS.find((c) => c.id === a.trigger.param)?.label ?? "automations.alertCondition.any")}`;
    if (a.trigger.kind === "event.job_finished") return `${label} · ${t(JOBS.find((j) => j.id === a.trigger.param)?.label ?? "automations.job.any")}`;
    return a.trigger.kind === "schedule.cron" || a.trigger.kind === "schedule.daily" ? `${label} · ${a.trigger.param}` : label;
  };

  const lastRunText = (id: string) => {
    const r = lastRuns[id];
    if (!r) return t("automations.lastRunNever");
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
            <Button variant="cta" onClick={() => setEditing({ draft: blankAutomation(t("automations.editor.defaultName")), isNew: true })}>
              + {t("automations.new")}
            </Button>
          ) : undefined
        }
      />
      {errMsg && <Notice kind="error">{errMsg}</Notice>}
      {localDrafts.length > 0 && canManage && (
        <Notice kind="info">
          <span>{t("automations.import.notice", { count: localDrafts.length })}</span>{" "}
          <Button variant="action" onClick={importLocalDrafts}>
            {t("automations.import.action")}
          </Button>{" "}
          <Button variant="action" onClick={dismissLocalDrafts}>
            {t("automations.import.dismiss")}
          </Button>
        </Notice>
      )}
      {!loading && records.length === 0 ? (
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
                          onConfirm={() => void handleDelete(a.id)}
                        />
                      </>
                    )}
                    <Switch
                      tone="ok"
                      id={`automation-enabled-${a.id}`}
                      label={t("automations.enable", { name })}
                      checked={a.enabled}
                      disabled={!canManage}
                      title={!canManage ? t("automations.enableLocked") : undefined}
                      onChange={(checked) => void handleToggle(a, checked)}
                    />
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
        <Dialog title={t("automations.dryRunName", { name: dry.item.name || t("automations.untitled") })} description={t("automations.dry.note")} onClose={() => setDry(null)} footer={<Button onClick={() => setDry(null)}>{t("ui.close")}</Button>}>
          <DryRunReport run={dry.report as unknown as ReturnType<typeof dryRun>} />
        </Dialog>
      )}
      {runsFor && (
        <Dialog title={t("automations.runsName", { name: runsFor.item.name || t("automations.untitled") })} description={t("automations.runs.bound")} onClose={() => setRunsFor(null)} footer={<Button onClick={() => setRunsFor(null)}>{t("ui.close")}</Button>}>
          {runsFor.runs.length === 0 ? (
            <Hint>{t("automations.runs.empty")}</Hint>
          ) : (
            <ul className="dry-list">
              {runsFor.runs.map((r) => (
                <li key={r.id}>
                  <StatusBadge variant="pill" tone={r.outcome === "ok" ? "ok" : r.outcome === "skipped" ? "warn" : "crit"}>
                    {t(`automations.outcome.${r.outcome}`)}
                  </StatusBadge>
                  <span>
                    {r.trigger_kind} · {new Date(r.started_at).toLocaleString()}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </Dialog>
      )}
      {confirmEnable && (
        <Dialog
          title={t("automations.enableConfirm.title", { name: confirmEnable.name || t("automations.untitled") })}
          description={t("automations.enableConfirm.body")}
          onClose={() => setConfirmEnable(null)}
          footer={
            <DialogActions>
              <Button variant="action" onClick={() => setConfirmEnable(null)}>
                {t("automations.editor.cancel")}
              </Button>
              <Button variant="cta" onClick={() => void confirmEnableNow()}>
                {t("automations.enableConfirm.confirm")}
              </Button>
            </DialogActions>
          }
        >
          <p>
            <strong>{t("automations.gate.permissions")}:</strong>{" "}
            {(() => {
              const perms = needsStepUpPermissions(confirmEnable);
              return perms.length === 0 ? t("automations.gate.permissionsNone") : perms.join(", ");
            })()}
          </p>
        </Dialog>
      )}
    </section>
  );
}
