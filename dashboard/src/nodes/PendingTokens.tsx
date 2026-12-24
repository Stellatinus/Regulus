import { useState } from "react";
import { revokeEnrollmentToken, type PendingEnrollment } from "../api";
import { useT } from "../i18n";
import { ConfirmButton, CopyIconButton, Notice, Input, Textarea, Text } from "../components";
import { errorMessage, type ListState } from "../useApiList";
import { formatDateTime } from "../time";

// PendingTokens lists the enrollment tokens nobody has used yet, so one that
// was pasted where it should not have been can be cancelled. A list that
// cannot be loaded (an older hub has none) is left out; it is not an error of
// the page.
export function PendingTokens({
  state,
  onChanged,
  onCancelled,
}: {
  state: ListState<PendingEnrollment>;
  onChanged: () => void;
  onCancelled: (token: PendingEnrollment) => void;
}) {
  const t = useT();
  const [error, setError] = useState("");
  if (state.kind === "error") return <Text as="p" tone="muted">{t("servers.pending.loadError")}</Text>;
  if (state.kind !== "ready" || state.items.length === 0) return null;

  const cancel = async (token: PendingEnrollment) => {
    setError("");
    try {
      await revokeEnrollmentToken(token.id);
      onCancelled(token);
    } catch (err) {
      setError(errorMessage(err));
    }
    onChanged();
  };

  return (
    <div aria-labelledby="pending-tokens-heading">
      <h4 id="pending-tokens-heading">{t("servers.pending.title")}</h4>
      <Text as="p" tone="muted">{t("servers.pending.intro")}</Text>
      {error && <Notice kind="error">{error}</Notice>}
      <ul>
        {state.items.map((token) => {
          const name = token.name || t("servers.pending.noName");
          return (
            <li key={token.id}>
              <strong>{name}</strong>{" "}
              <Text tone="muted">
                {t("servers.pending.detail", { user: token.created_by, expires: formatDateTime(token.expires_at) })}
              </Text>{" "}
              <ConfirmButton
                label={t("servers.pending.cancel", { name })}
                message={t("servers.pending.confirm", { name })}
                confirmLabel={t("servers.pending.confirmCancel")}
                onConfirm={() => void cancel(token)}
              />
            </li>
          );
        })}
      </ul>
    </div>
  );
}

// CommandBox shows a command in a box that keeps the whole row but for a
// square icon button. Where the browser cannot copy (the clipboard API needs
// HTTPS or localhost) the way to do it by hand is a line of its own under the
// command, in the warning colour (#427).
export function CommandBox({ label, copyLabel, command, wrap }: { label: string; copyLabel: string; command: string; wrap?: boolean }) {
  const t = useT();
  const [manual, setManual] = useState(false);
  return (
    <div className="command-box">
      <p className="command">
        {wrap ? (
          <Textarea readOnly rows={3} className="command-wrap" value={command} aria-label={label} onFocus={(e) => e.target.select()} mono />
        ) : (
          <Input readOnly value={command} aria-label={label} onFocus={(e) => e.target.select()} mono />
        )}
        <CopyIconButton text={command} label={copyLabel} copiedLabel={t("servers.add.copied")} onResult={(ok) => setManual(!ok)} />
      </p>
      {manual && (
        <p role="alert" className="copy-warning">
          {t("ui.copyManual")}
        </p>
      )}
    </div>
  );
}
