import { type UpdateStatus } from "../api";
import { useT } from "../i18n";
import { Button, Notice, Text } from "../components";

// needsInstaller says whether some unit needs install.sh because the Repair
// button cannot make it (#254): the hub says which it can (internal/hostsync).
export function needsInstaller(status: UpdateStatus): boolean {
  const host = status.host;
  return (
    (host?.differ?.length ?? 0) > 0 ||
    (host?.items ?? []).some((i) => !i.fixable && !isDataDirItem(i.id)) ||
    (host?.missing ?? []).some(
      (u) => !(host?.items ?? []).some((i) => i.name === u && i.fixable),
    )
  );
}

// The data_dir item (#378) is not repaired from the dashboard (a repair is
// asked in the data directory, which is what the installer does not watch yet)
// and not by install.sh: the command is `sudo regulus host-sync`.
function isDataDirItem(id: string): boolean {
  return id === "setting:data_dir" || id === "setting:agent_data_dir";
}

const BACKUP_DOC =
  "https://github.com/Stellatinus/Regulus/blob/main/docs/backup.md";

// HostCheck lists what this version needs on the server and the server lacks
// (units, directories, settings), with a Repair button for each one the hub can
// create, and the manual commands as the other way: the button is not the only
// one, and a failed repair points at them. A backup comes before the manual
// reinstall.
export function HostCheck({
  status,
  busy,
  needsInstaller,
  onRepair,
}: {
  status: UpdateStatus;
  busy: boolean;
  needsInstaller: boolean;
  onRepair: (items: string[]) => Promise<void>;
}) {
  const t = useT();
  const host = status.host;
  const items = host?.items ?? [];
  const fixable = items.filter((i) => i.fixable);
  // Missing units that have no item to repair (an older hub sends none).
  const unlisted = (host?.missing ?? []).filter(
    (u) => !items.some((i) => i.name === u),
  );
  const repair = status.host_repair;
  const waiting = status.host_repairing === true || busy;
  const sudoFix =
    fixable.length > 0 ||
    repair?.state === "failed" ||
    items.some((i) => isDataDirItem(i.id) && i.status === "missing");
  return (
    <Notice
      kind="warn"
      look="note"
      as="div"
      aria-label={t("updates.host.label")}
    >
      {host && <p>{t("updates.host.intro")}</p>}
      {(host?.differ?.length ?? 0) > 0 && (
        <p>
          {t("updates.host.differ", { units: (host?.differ ?? []).join(", ") })}
        </p>
      )}
      {unlisted.length > 0 && (
        <p>{t("updates.host.missing", { units: unlisted.join(", ") })}</p>
      )}
      {items.length > 0 && (
        <>
          <p>{t("updates.host.itemsIntro")}</p>
          <ul className="host-items">
            {items.map((i) => (
              <li key={i.id}>
                <span>
                  {t(`updates.host.kind.${i.kind}`)} <code>{i.name}</code>:{" "}
                  {t(`updates.host.status.${i.status}`)}
                </span>{" "}
                {i.fixable ? (
                  <Button
                    disabled={waiting}
                    aria-label={t("updates.host.repairOne", { name: i.name })}
                    onClick={() => void onRepair([i.id])}
                  >
                    {t("updates.host.repair")}
                  </Button>
                ) : (
                  <Text tone="muted">
                    {isDataDirItem(i.id) && i.status === "missing"
                      ? t("updates.host.dataDirSync")
                      : isDataDirItem(i.id)
                        ? ""
                        : t("updates.host.notFixable")}
                  </Text>
                )}
              </li>
            ))}
          </ul>
          {fixable.length > 1 && (
            <Button
              disabled={waiting}
              onClick={() => void onRepair(fixable.map((i) => i.id))}
            >
              {t("updates.host.repairAll")}
            </Button>
          )}
          {fixable.length > 0 && (
            <Text as="p" tone="muted">{t("updates.host.repairNote")}</Text>
          )}
        </>
      )}
      {status.host_repairing && (
        <Notice kind="success">{t("updates.host.repairing")}</Notice>
      )}
      {repair?.state === "done" && !status.host_repairing && (
        <>
          <Notice kind="success">{t("updates.host.repaired")}</Notice>
          {(repair.changes?.length ?? 0) > 0 && (
            <pre className="notes">{(repair.changes ?? []).join("\n")}</pre>
          )}
        </>
      )}
      {repair?.state === "failed" && !status.host_repairing && (
        <Notice kind="error">
          {t("updates.host.repairFailed", { error: repair.error ?? "" })}
        </Notice>
      )}
      {(sudoFix || needsInstaller) && (
        <p>
          {t("updates.host.backupFirst")}{" "}
          <a href={BACKUP_DOC} target="_blank" rel="noreferrer">
            {t("updates.host.backupLink")}
          </a>
        </p>
      )}
      {sudoFix && (
        <>
          <p>{t("updates.host.syncFix")}</p>
          <pre className="notes">sudo regulus host-sync</pre>
        </>
      )}
      {needsInstaller && (
        <>
          <p>{t("updates.host.fix")}</p>
          <pre className="notes">
            {`curl -fsSLO https://github.com/Stellatinus/Regulus/releases/download/v${status.current_version}/install.sh && sh install.sh --version ${status.current_version}`}
          </pre>
        </>
      )}
    </Notice>
  );
}
