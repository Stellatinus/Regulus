import { can, type User } from "./api";

// The one rule of what the dashboard draws (UX-3, #1020):
//
//   permission missing   the thing is not drawn at all, whole sections included
//   allowed but off      it is drawn with the reason and how to enable it
//                        (<Availability state="unavailable">)
//   allowed, not ready   it is drawn locked and labelled alpha or beta
//                        (<Availability state="alpha" | "beta">)
//
// Hiding protects nothing: the hub refuses on its own (SEC-10).
//
// Which permissions open a section lives here, so the dock and the address
// bar cannot disagree (ARCH-6).
export type Section = "nodes" | "disks" | "services" | "automations";

const SECTIONS: Record<Section, string[]> = {
  nodes: ["servers.read"],
  disks: ["inventory.read"],
  services: ["plugins.manage", "apps.manage"],
  automations: ["automations.read"],
};

export function canOpen(user: User | undefined, section: Section): boolean {
  return SECTIONS[section].some((p) => can(user, p));
}

// filesPermission is who would be allowed to use the file manager of a node,
// which is designed and not built (#237): until it has permissions of its own
// (files.read), the ones who may open a shell on the node.
export const FILES_PERMISSION = "terminal.open";
