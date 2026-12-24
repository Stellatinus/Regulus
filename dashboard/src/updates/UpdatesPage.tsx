import { useCallback, useEffect, useState } from "react";
import { ApiError, applyUpdate, can, checkForUpdates, downloadUpdate, fetchAgents, fetchUpdates, getBackupStatus, saveUpdateSettings, type Agent, type UpdateStatus } from "../api";
import { useT } from "../i18n";
import { useConnection } from "../live";
import { useSession } from "../session";
import { clearSessionCache, isUnreachableError, markRestoredFromCache, readSessionCache, writeSessionCache } from "../sessionCache";
import { errorMessage } from "../useApiList";
import { Notice } from "../components";
import { AutoUpdateCard } from "../settings/AutoUpdateCard";
import { Settings } from "./UpdateSettings";
import { UnitsAlerts } from "./UnitsAlerts";
import { UnitsCard } from "./UnitsCard";
import { Version } from "./Version";
import { POLL_MS } from "./shared";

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
      if (err instanceof ApiError && err.status === 401) {
        clearSessionCache();
        expired?.();
      } else {
        setError(errorMessage(err));
      }
    },
    [expired],
  );

  useEffect(() => {
    const controller = new AbortController();
    fetchUpdates(controller.signal).then(
      (next) => {
        writeSessionCache("updates", next);
        setStatus(next);
      },
      (err: unknown) => {
        if (controller.signal.aborted) return;
        if (err instanceof ApiError && err.status === 401) {
          fail(err);
          return;
        }
        if (isUnreachableError(err)) {
          const cached = readSessionCache<UpdateStatus>("updates");
          if (cached) {
            markRestoredFromCache();
            setStatus((prev) => prev ?? cached);
            return;
          }
        }
        fail(err);
      },
    );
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

// UnitsList is the units check of each remote server (#643, #707): only the
// servers where something is missing, inactive or different, or that do not
// report. The hub's own server has the Installation check instead, and a server
// where everything is in place is not listed.
function UnitsList() {
  const session = useSession();
  const connection = useConnection();
  const [agents, setAgents] = useState<Agent[]>([]);
  useEffect(() => {
    const controller = new AbortController();
    fetchAgents(controller.signal, true).then((list) => setAgents(Array.isArray(list) ? list : []), () => undefined);
    return () => controller.abort();
  }, [connection]);
  const canRepair = can(session?.user, "core.update");
  const remote = agents.filter((a) => a.role !== "hub" && a.status === "connected");
  return (
    <>
      {remote.map((a) => (
        <UnitsCard key={a.id} agent={a} canRepair={canRepair} hideOk />
      ))}
    </>
  );
}

export function UpdatesPage() {
  const t = useT();
  const session = useSession();
  const { status, error, busy, run } = useUpdateStatus();
  const mayBackup = can(session?.user, "backup.create");
  const [noBackupPassphrase, setNoBackupPassphrase] = useState(false);

  useEffect(() => {
    if (!mayBackup || !status?.checks_enabled) return;
    const c = new AbortController();
    getBackupStatus(c.signal).then(
      (b) => setNoBackupPassphrase(!b.passphrase_set),
      () => undefined,
    );
    return () => c.abort();
  }, [mayBackup, status?.checks_enabled]);
  const showNoBackupPassphrase = mayBackup && status?.checks_enabled === true && noBackupPassphrase;

  return (
    <>
      <UnitsAlerts />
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
          {showNoBackupPassphrase && (
            <Notice kind="warn" card>
              {t("updates.noBackupPassphrase")}
            </Notice>
          )}
          <Settings
            key={`${status.mode}/${status.channel}/${status.window_start ?? ""}/${status.window_end ?? ""}/${status.window_timezone ?? ""}`}
            status={status}
            busy={busy}
            onCheck={() => void run(checkForUpdates)}
            onSave={(mode, channel, window, everyMinutes) =>
              run(() => saveUpdateSettings(mode, channel, window, everyMinutes))
            }
          />
          <AutoUpdateCard kind="apt" />
          <AutoUpdateCard kind="system" />
          <UnitsList />
          <Version
            status={status}
            busy={busy}
            onDownload={() => void run(downloadUpdate)}
            onApply={(confirmLowerLevel) =>
              run(() => applyUpdate(confirmLowerLevel))
            }
          />
        </>
      )}
    </>
  );
}
