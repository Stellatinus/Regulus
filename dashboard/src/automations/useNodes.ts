import { useMemo } from "react";
import { displayName } from "../AgentList";
import { useSharedAgents } from "../agents";
import type { Agent } from "../api";
import { useT } from "../i18n";
import { triggerOption, type DryWords, type RequireKind } from "./model";

// The nodes the editor can point at: the hub's list of enrolled servers, as the Nodes page
// reads it. Outside the shell there is none (`agents` is null) and the dry run says so.
export function useNodes(): { agents: Agent[] | null; nodeName: (id: string) => string; words: DryWords; options: (current: string) => { value: string; label: string }[] } {
  const t = useT();
  const shared = useSharedAgents();
  const agents = shared?.state.kind === "ready" ? shared.state.agents : null;
  return useMemo(() => {
    const nodeName = (id: string): string => {
      if (id === "all") return t("automations.editor.allNodes");
      if (id === "") return t("automations.editor.sameNode");
      const found = agents?.find((a) => a.id === id);
      return found ? displayName(found) : id;
    };
    const words: DryWords = { node: nodeName, kind: (k: RequireKind) => t(`automations.requireKind.${k}`), trigger: (k) => t(triggerOption(k).label) };
    // The options for a node select: every server, and the saved one even if the hub no longer lists it.
    const options = (current: string) => {
      const list = (agents ?? []).map((a) => ({ value: a.id, label: displayName(a) }));
      return current !== "" && current !== "all" && !list.some((o) => o.value === current) ? [...list, { value: current, label: current }] : list;
    };
    return { agents, nodeName, words, options };
  }, [agents, t]);
}
