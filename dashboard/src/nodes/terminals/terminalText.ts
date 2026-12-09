import type { useT } from "../../i18n";
import { STEP_TIMEOUT_MS, type ChainState } from "./terminalChain";

// The words of a closed terminal and of a quick-command chain, in the page's
// language (the strings are in i18n; this only picks the key).
type Translate = ReturnType<typeof useT>;

export function reasonText(reason: string | null, t: Translate): string {
  if (reason === null) return "";
  if (reason.startsWith("failed:")) return t("nodes.terminal.reason.failed", { message: reason.slice(7) });
  switch (reason) {
    case "exit":
      return t("nodes.terminal.reason.exit");
    case "idle_timeout":
      return t("nodes.terminal.reason.idle_timeout");
    case "revoked":
      return t("nodes.terminal.reason.revoked");
    case "node_disabled":
      return t("nodes.terminal.reason.node_disabled");
    case "error":
      return t("nodes.terminal.reason.error");
    case "lost":
      return t("nodes.terminal.reason.lost");
    case "restored":
      return t("nodes.terminal.reason.restored");
    case "stepup":
      return t("nodes.terminal.reason.stepup");
    default:
      return t("nodes.terminal.reason.other", { reason });
  }
}

export function chainText(chain: ChainState, t: Translate): string {
  const minutes = Math.round(STEP_TIMEOUT_MS / 60000);
  const name = chain.command.name;
  const total = chain.command.steps.length;
  switch (chain.kind) {
    case "running":
      return t("nodes.terminal.quick.running", { name, step: chain.step, total, command: chain.command.steps[chain.step - 1].command, minutes });
    case "failed":
      return t("nodes.terminal.quick.failed", { name, step: chain.step, total, status: chain.status });
    case "timeout":
      return t("nodes.terminal.quick.timeout", { name, step: chain.step, total, minutes });
    case "stopped":
      return t("nodes.terminal.quick.stopped", { name, step: chain.step, total });
    case "done":
      return t("nodes.terminal.quick.done", { name });
  }
}
