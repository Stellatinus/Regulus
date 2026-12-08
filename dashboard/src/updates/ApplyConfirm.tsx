import type { UpdateChannel, UpdateStatus } from "../api";
import { useT } from "../i18n";
import { Button } from "../components";

// ApplyConfirm is the question before an update is installed: the version, the
// lower-level yes when the update moves to a less stable level (#487), and the
// install and cancel buttons.
export function ApplyConfirm({
  version,
  low,
  lowerOk,
  onLowerOk,
  busy,
  onApply,
  onCancel,
}: {
  version: string;
  low: UpdateStatus["lower_level"];
  lowerOk: boolean;
  onLowerOk: (ok: boolean) => void;
  busy: boolean;
  onApply: () => void;
  onCancel: () => void;
}) {
  const t = useT();
  const channelName = (c: UpdateChannel) => t(`updates.channel.${c}`);
  return (
    <div role="group" aria-label={t("updates.confirm.label")}>
      <p>{t("updates.confirm.text", { version })}</p>
      {low && <LowerLevelChoice toLevel={channelName(low.to_level)} checked={lowerOk} onChange={onLowerOk} />}
      <p className="row-actions">
        <Button disabled={busy || (low !== undefined && !lowerOk)} onClick={onApply}>
          {t("updates.action.installNow")}
        </Button>
        <Button onClick={onCancel}>{t("updates.action.cancel")}</Button>
      </p>
    </div>
  );
}

// LowerLevelChoice is the checkbox of the yes to an update that moves to a less stable level.
function LowerLevelChoice({ toLevel, checked, onChange }: { toLevel: string; checked: boolean; onChange: (ok: boolean) => void }) {
  const t = useT();
  return (
    <label className="choice">
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      {t("updates.lower.confirm", { toLevel })}
    </label>
  );
}
