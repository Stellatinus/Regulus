import { useCallback, useEffect, useState } from "react";
import { ApiError, can, dismissAlert, fetchAlerts, type Alert } from "../api";
import { Button, CopyButton, Notice, Text } from "../components";
import { useT, type MessageKey } from "../i18n";
import { useConnection } from "../live";
import { useSession } from "../session";
import { errorMessage } from "../useApiList";
import { formatDateTime } from "../time";

const POLL_MS = 30_000;

// UnitsAlerts is what the hub keeps about the units an update left behind
// (#691): for every machine, or for the one named by `subject`. The hub made
// the alert, so it is the same after a reload, a restart, on another browser
// and for another administrator. The open ones show the units and the command;
// the closed ones stay readable, and say whether you dismissed them or the hub
// closed them.
export function UnitsAlerts({ subject }: { subject?: string }) {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const connection = useConnection();
  const allowed = can(session?.user, "core.update") && can(session?.user, "alerts.read");
  const [alerts, setAlerts] = useState<Alert[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const read = useCallback((signal?: AbortSignal) => {
    // A failed read keeps what is shown; the next one tries again.
    fetchAlerts(signal).then(
      (list) => setAlerts(Array.isArray(list) ? list.filter((a) => a.condition === "units_behind") : []),
      () => undefined,
    );
  }, []);

  useEffect(() => {
    if (!allowed) return;
    const controller = new AbortController();
    read(controller.signal);
    const timer = window.setInterval(() => read(controller.signal), POLL_MS);
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [allowed, connection, read]);

  const dismiss = async (id: number) => {
    setError("");
    setBusy(true);
    try {
      await dismissAlert(id);
      read();
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) expired?.();
      else setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  if (!allowed) return null;
  const mine = alerts.filter((a) => !subject || a.subject === subject);
  const open = mine.filter((a) => a.state !== "resolved" && !a.dismissed_at);
  const closed = mine.filter((a) => a.state === "resolved" || a.dismissed_at);
  if (mine.length === 0 && !error) return null;

  const server = (a: Alert) => (a.subject === "hub:units" ? t("updates.alert.hub") : a.subject_name);
  const text = (a: Alert) => (
    <>
      <p>{t("updates.alert.units", { server: server(a), units: a.args?.units ?? "" })}</p>
      <p>{t("updates.alert.run")}</p>
      <pre className="notes">{a.args?.command}</pre>
      <p>
        <CopyButton text={a.args?.command ?? ""} label={t("updates.alert.copy")} />
      </p>
    </>
  );
  const ending = (a: Alert) => {
    if (a.state !== "resolved") return t("updates.alert.dismissed");
    const key: MessageKey =
      a.resolve_reason === "recovered" ? "updates.alert.recovered" : a.resolve_reason === "replaced" ? "updates.alert.replaced" : "updates.alert.closed";
    return t(key);
  };

  return (
    <>
      {error && <Notice kind="error">{error}</Notice>}
      {open.map((a) => (
        <Notice key={a.id} kind="warn" box>
          <strong>{t("updates.alert.title")}</strong>
          {text(a)}
          <Button disabled={busy} onClick={() => void dismiss(a.id)}>
            {t("updates.alert.dismiss")}
          </Button>
        </Notice>
      ))}
      {closed.length > 0 && (
        <details>
          <summary>{t("updates.alert.history", { count: closed.length })}</summary>
          {closed.map((a) => (
            <div key={a.id}>
              <Text as="p" tone="muted">
                {formatDateTime(a.opened_at)}: {ending(a)}
              </Text>
              {text(a)}
            </div>
          ))}
        </details>
      )}
    </>
  );
}
