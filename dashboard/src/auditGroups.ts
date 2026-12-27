// The macro groups of the audit log: Recent activity is filtered by them
// (#514). A group is not a list of its own: it is read from the name of an
// event, so an event a newer hub adds falls into the group its name says, or
// into "other". A test checks that every event the dashboard has a text for is
// in a group, so a new event is not forgotten here.
export type AuditGroup = "security" | "nodes" | "accounts" | "plugins" | "other";

// The groups in the order they are offered.
export const AUDIT_GROUPS: readonly AuditGroup[] = ["security", "nodes", "accounts", "plugins", "other"];

const RULES: readonly [AuditGroup, RegExp][] = [
  // Sign-in and access: sessions, passwords, two factors, API tokens, setup, and
  // the backups (a backup holds every key of the hub), and the moves of the
  // hub's database to the other backend (#124, every account and key moves).
  ["security", /^(login|password_|reauthenticated$|recovery_|session_|setup$|reset_|two_factor_|passkey_|step_up_|api_token_|backup_|database_|replication_|failover_|delegation_|oob_|hub_promote_|hub_demoted)/],
  // Accounts and roles.
  ["accounts", /^(user_|role_)/],
  // Servers, their updates and their alerts, the core's updates, and the SSH
  // terminal of a server.
  ["nodes", /^(agent_|agents_|enroll_|update_|alert_|terminal_|node_ssh_|node_restart_|node_shutdown_|node_wake_|node_power_|inventory_)/],
  // terminal of a server, and the disks' health (#149).
  ["nodes", /^(agent_|agents_|enroll_|update_|alert_|terminal_|node_ssh_|node_restart_|node_shutdown_|node_wake_|node_power_|disk_|manager_)/],
  // Plugins (the store), apps (Docker and the apps on the hub) and, later,
  // automations.
  ["plugins", /^(plugin_|app_|apps_|automation_|features_|notify_)/],
];

// auditGroup is the group of an event.
export function auditGroup(event: string): AuditGroup {
  for (const [group, re] of RULES) if (re.test(event)) return group;
  return "other";
}
