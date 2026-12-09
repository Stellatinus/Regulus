import { useCallback, useEffect, useState } from "react";
import { ApiError, applyUpdate, checkForUpdates, downloadUpdate, fetchUpdates, saveUpdateSettings, type UpdateStatus } from "../api";
import { useT } from "../i18n";
import { useConnection } from "../live";
import { ServerUpdates } from "./ServerUpdates";
import { useSession } from "../session";
import { errorMessage } from "../useApiList";
import { Notice } from "../components";
import { AutoUpdateCard } from "../settings/AutoUpdateCard";
import { Servers } from "./Servers";
import { Settings } from "./UpdateSettings";
import { Version } from "./Version";
import { POLL_MS } from "./shared";
import { useRollout } from "./useRollout";

// UpdatesPage shows the version of the hub, whether a newer release exists, and
// lets those with core.update check, download and install it and choose how the
// hub behaves. Installing is done by a root helper of the hub's server, which
// checks the release again; the hub restarts in the middle of it.
export function useUpdateStatus() {
  const session = useSession();
  const expired = session?.expired;
  const connection = useConnection();
  const [status, setStatus] = useState<UpdateStatus | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  // fail ends the login on a 401 and shows anything else.
  const fail = useCallback(
    (err: unknown) => {
      if (err instanceof ApiError && err.status === 401) expired?.();
      else setError(errorMessage(err));
    },
    [expired],
  );

  useEffect(() => {
    const controller = new AbortController();
    fetchUpdates(controller.signal).then(setStatus, (err: unknown) => {
      if (!controller.signal.aborted) fail(err);
    });
    return () => controller.abort();
    // Read again when the stream to the hub comes back: the hub may have
    // restarted on a new version, and what is shown belongs to the old one
    // (#695, as the servers are read again, #531).
  }, [fail, connection]);

  // While the hub works in the background, ask again until it is done.
  const working =
    status?.downloading ||
    status?.checking ||
    status?.applying ||
    status?.host_repairing;
  useEffect(() => {
    if (!working) return;
    const controller = new AbortController();
    const timer = window.setInterval(() => {
      fetchUpdates(controller.signal).then(setStatus, () => {
        // keep what is shown; the next round tries again
      });
    }, POLL_MS);
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [working]);

  const run = async (action: () => Promise<UpdateStatus>) => {
    setError("");
    setBusy(true);
    try {
      setStatus(await action());
    } catch (err) {
      fail(err);
      // The hub may have recorded why (check_error); show it too.
      fetchUpdates().then(setStatus, () => undefined);
    } finally {
      setBusy(false);
    }
  };

  return { status, error, busy, run };
}

export function UpdatesPage() {
  const t = useT();
  const { status, error, busy, run } = useUpdateStatus();
  const [rollout, setRollout, rolloutError] = useRollout(
    status?.current_version ?? "",
  );

  return (
    <>
      {error && (
        <Notice kind="error" card>
          {error}
        </Notice>
      )}
      {status === null ? (
        !error && (
          <Notice kind="success" card>
            {t("updates.loading")}
          </Notice>
        )
      ) : (
        <>
          <Settings
            key={`${status.mode}/${status.channel}/${status.window_start ?? ""}/${status.window_end ?? ""}`}
            status={status}
            busy={busy}
            onCheck={() => void run(checkForUpdates)}
            onSave={(mode, channel, window) =>
              run(() => saveUpdateSettings(mode, channel, window))
            }
          />
          <AutoUpdateCard kind="apt" />
          <AutoUpdateCard kind="system" />
          <ServerUpdates
            status={status}
            rollout={rollout}
            onRollout={setRollout}
          />
          <Version
            status={status}
            busy={busy}
            onDownload={() => void run(downloadUpdate)}
            onApply={(confirmLowerLevel) =>
              run(() => applyUpdate(confirmLowerLevel))
            }
          />
          <Servers
            rollout={rollout}
            setRollout={setRollout}
            loadError={rolloutError}
          />
        </>
      )}
    </>
  );
}
