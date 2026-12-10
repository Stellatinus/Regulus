import { useState, type FormEvent } from "react";
import {
  QUICK_MAX_COMMANDS,
  QUICK_MAX_COMMAND_LENGTH,
  QUICK_MAX_STEPS,
  apiErrorText,
  saveQuickCommands,
  type QuickCommand,
} from "../../api";
import { useT } from "../../i18n";
import { validateQuickCommands, type QuickProblem } from "./terminalChain";
import { newId } from "./terminalLayout";
import { Button, Dialog, Hint, Checkbox, Input } from "../../components";

// The editor of the quick commands of the user: a list of commands, each with
// a name, an ordered list of steps (one line each) and a stop-on-error switch.
// Save replaces the whole list on the hub (PUT /api/me/quick-commands); the
// limits are the hub's, checked here first so the message says which step.
const move = <T,>(list: T[], from: number, delta: -1 | 1): T[] => {
  const to = from + delta;
  if (to < 0 || to >= list.length) return list;
  const next = [...list];
  [next[from], next[to]] = [next[to], next[from]];
  return next;
};

export function QuickCommandsEditor({ commands, onClose, onSaved }: { commands: QuickCommand[]; onClose: () => void; onSaved: (list: QuickCommand[]) => void }) {
  const t = useT();
  const [draft, setDraft] = useState<QuickCommand[]>(() => commands.map((c) => ({ ...c, steps: c.steps.map((s) => ({ ...s })) })));
  const [problems, setProblems] = useState<QuickProblem[]>([]);
  const [failure, setFailure] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const change = (index: number, fn: (c: QuickCommand) => QuickCommand) => setDraft((d) => d.map((c, i) => (i === index ? fn(c) : c)));

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const clean = draft.map((c) => ({ ...c, name: c.name.trim(), steps: c.steps.map((s) => ({ command: s.command.trim() })) }));
    const found = validateQuickCommands(clean);
    setProblems(found);
    setFailure(null);
    if (found.length > 0) return;
    setBusy(true);
    saveQuickCommands(clean).then(
      (saved) => onSaved(saved),
      (err: unknown) => {
        setBusy(false);
        setFailure(t("nodes.terminal.quick.saveFailed", { message: apiErrorText(t, err) }));
      },
    );
  };

  const problemText = (p: QuickProblem): string => {
    const base = { command: p.command + 1, step: "step" in p ? p.step + 1 : 0, max: 0 };
    switch (p.key) {
      case "nodes.terminal.quick.errTooMany":
        return t(p.key, { ...base, max: QUICK_MAX_COMMANDS });
      case "nodes.terminal.quick.errTooManySteps":
        return t(p.key, { ...base, max: QUICK_MAX_STEPS });
      case "nodes.terminal.quick.errStepLong":
        return t(p.key, { ...base, max: QUICK_MAX_COMMAND_LENGTH });
      default:
        return t(p.key, base);
    }
  };

  return (
    <Dialog
      title={t("nodes.terminal.quick.title")}
      onClose={onClose}
      onSubmit={submit}
      noValidate
      className="quick-editor"
      busy={busy}
      error={failure}
      submitVariant="primary"
      submitLabel={t("nodes.terminal.quick.save")}
      cancelLabel={t("nodes.terminal.quick.cancel")}
    >
        <Hint>{t("nodes.terminal.quick.intro")}</Hint>
        <ul className="quick-list">
          {draft.map((c, i) => {
            const name = c.name.trim() || `${i + 1}`;
            return (
              <li key={c.id} className="quick-item">
                <div className="quick-item-head">
                  <Input
                    value={c.name}
                    aria-label={`${t("nodes.terminal.quick.name")} ${i + 1}`}
                    onChange={(e) => change(i, (x) => ({ ...x, name: e.target.value }))}
                  />
                  <Button className="icon-btn" aria-label={t("nodes.terminal.quick.moveUp", { name })} disabled={i === 0} onClick={() => setDraft((d) => move(d, i, -1))}>
                    ↑
                  </Button>
                  <Button className="icon-btn" aria-label={t("nodes.terminal.quick.moveDown", { name })} disabled={i === draft.length - 1} onClick={() => setDraft((d) => move(d, i, 1))}>
                    ↓
                  </Button>
                  <Button className="icon-btn" aria-label={t("nodes.terminal.quick.remove", { name })} onClick={() => setDraft((d) => d.filter((_, j) => j !== i))}>
                    ×
                  </Button>
                </div>
                <Checkbox labelClassName="quick-check" checked={c.report_result} onChange={(e) => change(i, (x) => ({ ...x, report_result: e.target.checked, stop_on_error: e.target.checked ? x.stop_on_error : false }))} label={t("nodes.terminal.quick.reportResult")} />
                <Checkbox labelClassName="quick-check" checked={c.stop_on_error} disabled={!c.report_result} onChange={(e) => change(i, (x) => ({ ...x, stop_on_error: e.target.checked }))} label={t("nodes.terminal.quick.stopOnError")} />
                {!c.report_result && <Hint>{t("nodes.terminal.quick.reportOff")}</Hint>}
                <ol className="quick-steps" aria-label={`${t("nodes.terminal.quick.steps")}: ${name}`}>
                  {c.steps.map((s, j) => (
                    <li key={j}>
                      <Input
                        mono
                        value={s.command}
                        placeholder={t("nodes.terminal.quick.stepPlaceholder")}
                        aria-label={t("nodes.terminal.quick.step", { n: j + 1, name })}
                        onChange={(e) => change(i, (x) => ({ ...x, steps: x.steps.map((st, k) => (k === j ? { command: e.target.value } : st)) }))}
                      />
                      <Button className="icon-btn" aria-label={t("nodes.terminal.quick.stepUp", { n: j + 1, name })} disabled={j === 0} onClick={() => change(i, (x) => ({ ...x, steps: move(x.steps, j, -1) }))}>
                        ↑
                      </Button>
                      <Button className="icon-btn" aria-label={t("nodes.terminal.quick.stepDown", { n: j + 1, name })} disabled={j === c.steps.length - 1} onClick={() => change(i, (x) => ({ ...x, steps: move(x.steps, j, 1) }))}>
                        ↓
                      </Button>
                      <Button className="icon-btn" aria-label={t("nodes.terminal.quick.removeStep", { n: j + 1, name })} onClick={() => change(i, (x) => ({ ...x, steps: x.steps.filter((_, k) => k !== j) }))}>
                        ×
                      </Button>
                    </li>
                  ))}
                </ol>
                <Button className="quick-add-step" disabled={c.steps.length >= QUICK_MAX_STEPS} onClick={() => change(i, (x) => ({ ...x, steps: [...x.steps, { command: "" }] }))}>
                  {t("nodes.terminal.quick.addStep")}
                </Button>
              </li>
            );
          })}
        </ul>
        <Button
          className="quick-add"
          disabled={draft.length >= QUICK_MAX_COMMANDS}
          onClick={() => setDraft((d) => [...d, { id: newId(), name: t("nodes.terminal.quick.newName"), steps: [{ command: "" }], stop_on_error: false, report_result: false }])}
        >
          {t("nodes.terminal.quick.add")}
        </Button>
        {problems.length > 0 && (
          <ul className="quick-problems" role="alert">
            {problems.map((p, i) => (
              <li key={i}>{problemText(p)}</li>
            ))}
          </ul>
        )}
    </Dialog>
  );
}
