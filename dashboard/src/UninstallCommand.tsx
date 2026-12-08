import { useT } from "./i18n";
import { CopyButton } from "./components";

// UNINSTALL_COMMAND removes the agent from the machine (install.sh --uninstall,
// #391). It does not need the hub: revoking a server does not uninstall it.
export const UNINSTALL_COMMAND =
  "curl -fsSLO https://github.com/Stellatinus/Regulus/releases/latest/download/install.sh && sudo sh install.sh --uninstall";

// UninstallCommand shows the command to run on the server, with a copy button.
export function UninstallCommand() {
  const t = useT();
  return (
    <div className="command-box">
      <code className="mono wrap" aria-label={t("servers.server.uninstallCommand")}>
        {UNINSTALL_COMMAND}
      </code>
      <CopyButton text={UNINSTALL_COMMAND} label={t("servers.server.uninstallCopy")} />
      <p className="muted">{t("servers.server.uninstallHint")}</p>
    </div>
  );
}
