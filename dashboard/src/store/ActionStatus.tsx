import { type StoreProgress } from "../api";
import { useT, type MessageKey } from "../i18n";
import { stepText } from "./errors";
import { ActionNotice, Working } from "./logic";
import { Hint, ProgressBar, Text } from "../components";

// ActionStatus says what the running action is, with a progress bar and the
// current step (#530), or how the last one ended. bar is false when the bar is
// drawn elsewhere (inside the card of the plugin that is busy).
export function ActionStatus({ working, notice, progress, bar = true }: { working: Working | null; notice: ActionNotice | null; progress: StoreProgress | null; bar?: boolean }) {
  const t = useT();
  if (working)
    return (
      <div>
        <Hint variant="section" role="status" busy>
          {t(`store.working.${working.action}` as MessageKey, { name: working.name })}
        </Hint>
        {bar && <StepBar progress={progress} label={working.name} />}
      </div>
    );
  // Another administrator's operation failed and nothing of ours says otherwise.
  if (!notice && progress?.state === "failed")
    return (
      <div role="alert" className="offline-banner">
        <StepBar progress={progress} label={progress.plugin} />
      </div>
    );
  if (!notice) return null;
  return notice.kind === "error" ? (
    <Text as="p" role="alert" className="offline-banner" mb={16}>
      {notice.text}
    </Text>
  ) : (
    <Hint variant="section" role="status">
      {notice.text}
    </Hint>
  );
}

// StepBar is the progress bar and the text of the step. The download has a
// real percentage; the other steps, an indeterminate bar with their name. The
// step is in a polite live region, so it is announced as it changes.
export function StepBar({ progress, label }: { progress: StoreProgress | null; label: string }) {
  const t = useT();
  const text = stepText(t, progress);
  const failed = progress?.state === "failed";
  const known = !!progress && !failed && progress.percent >= 0;
  return <ProgressBar tone="step" label={label} text={text} valueText={text} announce="text" failed={failed} percent={known ? progress.percent : undefined} />;
}
