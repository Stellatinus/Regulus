import type { PermissionInfo } from "./api";

// The permission catalogue the hub lists (internal/auth/permissions.go).
export const CATALOGUE: PermissionInfo[] = [
  { id: "servers.read", description: "See the servers and their metrics" },
  { id: "servers.manage", description: "Add, rename and remove servers" },
  { id: "servers.power", description: "Restart or shut down a server" },
  { id: "servers.forget", description: "Forget a revoked server" },
  { id: "layout.edit", description: "Arrange the dashboard" },
  { id: "users.manage", description: "Manage accounts" },
  { id: "roles.manage", description: "Manage roles" },
  { id: "audit.read", description: "Read the audit log" },
  {
    id: "inventory.read",
    description:
      "See the hardware inventory: the disks of the servers with their serial numbers, and where a disk moved",
  },
  {
    id: "inventory.system",
    description:
      "See the full inventory of a server: network and listening ports, hardware, drivers, local accounts and groups, packages, services and settings; and ask for a new one",
  },
  { id: "alerts.read", description: "See the alerts and the rules that raise them" },
  { id: "alerts.acknowledge", description: "Acknowledge an alert" },
  { id: "alerts.manage", description: "Change the alert rules" },
  {
    id: "backup.create",
    description: "Make and download an encrypted backup of the hub",
  },
  { id: "backup.restore", description: "Restore a backup kept on the hub" },
  { id: "settings.view", description: "See the system settings of the hub: features, network, database and metrics" },
  { id: "terminal.open", description: "Open a terminal on a server from the browser" },
  { id: "plugins.manage", description: "See the plugin store, and install, update and remove plugins" },
  { id: "apps.manage", description: "See the apps, install Docker, add an app from a Compose file, and start, stop and remove apps" },
  { id: "automations.read", description: "See automation definitions and their run plan" },
  { id: "automations.manage", description: "Create, edit and delete automation drafts" },
  { id: "storage.migrate", description: "Move the hub's data between SQLite and PostgreSQL: check a target, copy and verify, and prepare the switch" },
  {
    id: "core.update",
    description: "Check for, download and choose how to update Regulus",
  },
];

export const ADMIN_PERMISSIONS = CATALOGUE.map((p) => p.id);
export const VIEWER_PERMISSIONS = ["servers.read", "layout.edit"];
