package auth

import "strings"

// The macro groups of the audit log (#514, #565). A group is not a list of
// events: it is read from the name of an event, so an event a newer hub adds
// falls into the group its name says, or into "other".
//
// The hub owns the mapping because the server-side filter needs it in SQL, and
// the dashboard keeps its own copy (dashboard/src/auditGroups.ts) to draw the
// chips and to group the entries it already has. A test in this package reads
// that file and fails when the two differ, so there is one mapping in effect.

// Audit group names, as the `group` parameter of GET /api/audit takes them.
const (
	AuditGroupSecurity = "security"
	AuditGroupNodes    = "nodes"
	AuditGroupAccounts = "accounts"
	AuditGroupPlugins  = "plugins"
	AuditGroupOther    = "other"
)

// auditGroupRule is one group: the events that start with a prefix, and the
// events that are exactly a name.
type auditGroupRule struct {
	group    string
	prefixes []string
	exact    []string
}

// auditGroupRules are checked in order; the first that matches wins. The order
// and the content follow auditGroups.ts.
var auditGroupRules = []auditGroupRule{
	{AuditGroupSecurity, []string{"login", "password_", "recovery_", "session_", "reset_", "two_factor_", "passkey_", "step_up_", "api_token_", "backup_", "database_", "replication_", "failover_", "delegation_", "oob_", "hub_promote_", "hub_demoted"}, []string{"reauthenticated", "setup"}},
	{AuditGroupAccounts, []string{"user_", "role_"}, nil},
	{AuditGroupNodes, []string{"agent_", "agents_", "enroll_", "update_", "alert_", "terminal_", "node_ssh_", "node_restart_", "node_shutdown_", "node_wake_", "node_power_", "inventory_"}, nil},
	{AuditGroupNodes, []string{"agent_", "agents_", "enroll_", "update_", "alert_", "terminal_", "node_ssh_", "node_restart_", "node_shutdown_", "node_wake_", "node_power_", "disk_", "manager_"}, nil},
	{AuditGroupPlugins, []string{"plugin_", "app_", "apps_", "automation_", "features_", "notify_"}, nil},
}

// AuditGroups lists the groups in the order the dashboard offers them.
var AuditGroups = []string{AuditGroupSecurity, AuditGroupNodes, AuditGroupAccounts, AuditGroupPlugins, AuditGroupOther}

// ValidAuditGroup reports whether name is a group GET /api/audit accepts.
func ValidAuditGroup(name string) bool {
	for _, g := range AuditGroups {
		if g == name {
			return true
		}
	}
	return false
}

// AuditGroupOf is the group of an event.
func AuditGroupOf(event string) string {
	for _, r := range auditGroupRules {
		if r.matches(event) {
			return r.group
		}
	}
	return AuditGroupOther
}

func (r auditGroupRule) matches(event string) bool {
	for _, e := range r.exact {
		if event == e {
			return true
		}
	}
	for _, p := range r.prefixes {
		if strings.HasPrefix(event, p) {
			return true
		}
	}
	return false
}

// likeEscape escapes the characters LIKE treats as a pattern, for a pattern
// written with ESCAPE '\'.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// groupClause is the SQL condition (and its arguments) for the events of a
// group. "other" is every event no other group matches.
func groupClause(group string) (string, []any) {
	var conds []string
	var args []any
	add := func(r auditGroupRule) {
		for _, e := range r.exact {
			conds = append(conds, `event = ?`)
			args = append(args, e)
		}
		for _, p := range r.prefixes {
			conds = append(conds, `event LIKE ? ESCAPE '\'`)
			args = append(args, likeEscape(p)+"%")
		}
	}
	if group == AuditGroupOther {
		for _, r := range auditGroupRules {
			add(r)
		}
		return "NOT (" + strings.Join(conds, " OR ") + ")", args
	}
	for _, r := range auditGroupRules {
		if r.group == group {
			add(r)
		}
	}
	return "(" + strings.Join(conds, " OR ") + ")", args
}
