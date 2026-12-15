import type { Agent } from "../api";
import type { SelectOption } from "../components";
import type { Translator } from "../widgets/registry";

// The options of the "Node" list of the Apps pages: one per server. The hub's
// own server has the empty value (the hub runs its apps itself) and is named
// "<name> (hub)"; another server has its id.
export function nodeOptions(servers: Agent[], t: Translator): SelectOption[] {
  return servers.map((s) => {
    const isHub = s.role === "hub";
    const label = s.name || s.hostname || s.id;
    return { value: isHub ? "" : s.id, label: isHub ? t("apps.node.hub", { name: label }) : label };
  });
}
