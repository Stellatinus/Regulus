package auth

import (
	"context"
	"encoding/json"
)

// Audit detail codes (#368). The detail of an audit entry is English text; the
// entry also carries a code and arguments so that the dashboard can show it in
// the viewer's language without reading the English words. A code is a stable
// id, and the dashboard has a text for it in `users.detail.<code>`
// (dashboard/src/i18n/messages/users.*.ts); a test there fails when a code has
// no text in either language. Add a code here only together with those texts.
const (
	CodeRole                   = "role"                   // role
	CodeFromTo                 = "from_to"                // from, to
	CodeFromVersionMessage     = "from_version_message"   // version, message
	CodeFromVersion            = "from_version"           // version
	CodeLowerLevel             = "lower_level"            // from_level, from_version, to_level, to_version
	CodeLowerLevelServers      = "lower_level_servers"    // servers, to_level, to_version
	CodeOtherSessionsEnded     = "other_sessions_ended"   //
	CodeResetLinkUsed          = "reset_link_used"        //
	CodeSessionsEnded          = "sessions_ended"         //
	CodeSessionsEndedByCommand = "sessions_ended_command" //
	CodeFirstAdmin             = "first_admin"            //
	CodeResetAdminCommand      = "reset_admin_command"    //
	CodeWrongSecondFactor      = "wrong_second_factor"    //
	CodeAccountDisabled        = "account_disabled"       //
	CodeRecoveryCode           = "recovery_code"          //
	CodePort                   = "port"                   // port
	CodeRolloutStarted         = "rollout_started"        // servers, wave
	CodeRolloutState           = "rollout_state"          // state: stopped, done or failed
	CodeRoleRenamed            = "role_renamed"           // name, permissions
	CodePermissions            = "permissions"            // permissions: ids separated by commas
	CodeCreateAdminCommand     = "create_admin_command"   //

	// Details that were English only (#372).
	CodeUpdateSettings       = "update_settings"        // mode, channel
	CodeUpdateSettingsWindow = "update_settings_window" // mode, channel, from, to
	CodeDownloaded           = "update_downloaded"      // archive, sha256, verified
	CodeDownloadFailed       = "update_download_failed" // error: the system's own text, English
	CodeTwoFactorSettings    = "two_factor_settings"    // the password check of the two-factor settings failed
	// Passkeys (#50): a sign-in with the password refused because a passkey is
	// required, and a sign counter that did not advance (a cloned authenticator).
	CodePasskeyRequired  = "passkey_required"
	CodePasskeyClone     = "passkey_clone"
	CodeReauthentication = "reauthentication" // the password check of a re-authentication failed

	// API tokens (#406).
	CodeAPIToken        = "api_token"              // name, permissions: ids separated by commas
	CodeAPITokenName    = "api_token_name"         // name
	CodeAPITokenRequest = "api_token_request"      // method, path
	CodeAPITokenLimited = "api_token_rate_limited" //

	// Backups (#408).
	CodeAgentsOff = "agents_off" // servers: how many remote agents were connected (#459)

	CodeBackupRestored = "backup_restored" // time, version: when the backup was made and by which release

	// Alerts (#415).
	CodeAlertOpened       = "alert_opened"       // condition, server, severity
	CodeAlertResolved     = "alert_resolved"     // condition, server, reason: recovered, subject_gone or rule_disabled
	CodeAlertAcknowledged = "alert_acknowledged" // condition, server
	CodeAlertRuleChanged  = "alert_rule_changed" // condition, enabled, threshold, critical, duration, severity
	// The units an update left behind (#691): the text in full.
	CodeAlertUnitsOpened    = "alert_units_opened"    // server, units, command
	CodeAlertUnitsResolved  = "alert_units_resolved"  // server, reason, units, command
	CodeAlertUnitsDismissed = "alert_units_dismissed" // server, units, command
	CodeAlertDismissed      = "alert_dismissed"       // condition, server
	// A delivery channel (#650): channel, kind and, for a change, the names of the fields.
	CodeAlertChannelCreated    = "alert_channel_created"
	CodeAlertChannelChanged    = "alert_channel_changed" // fields
	CodeAlertChannelDeleted    = "alert_channel_deleted"
	CodeAlertChannelTestSent   = "alert_channel_test_sent"
	CodeAlertChannelTestFailed = "alert_channel_test_failed"
	// CodeAlertDeliveryFailed is a message that gave up (#414): the channel, its kind and the attempts.
	CodeAlertDeliveryFailed = "alert_delivery_failed" // channel, kind, attempts
	// CodeNotifyRelayDropped is a relayed notification that was dropped (#729).
	CodeNotifyRelayDropped = "notify_relay_dropped" // reason: denied, size_limit, rate_limit, no_channel or unavailable; count

	// The SSH terminal (docs/node-access.md, "Revision of 2026-12-02"). Never
	// content: who, which node, why it ended, how long and how many bytes.
	CodeTerminalOpened  = "terminal_opened"   // account: the local account of the node
	CodeTerminalClosed  = "terminal_closed"   // reason, seconds, bytes_in, bytes_out
	CodeTerminalDenied  = "terminal_denied"   // reason
	CodeNodeSSHEnabled  = "node_ssh_enabled"  // account
	CodeNodeSSHDisabled = "node_ssh_disabled" // account

	// The power commands (#705): restart and shut down a node.
	CodeNodePowerRequested = "node_power_requested" // action: restart or shutdown
	CodeNodePowerResult    = "node_power_result"    // action, outcome: accepted, failed or connection_lost
	CodeNodePowerDenied    = "node_power_denied"    // reason

	// The inventory of a server (#62).
	CodeInventoryRead    = "inventory_read"    // state: reported, not_reported or offline
	CodeInventoryRefresh = "inventory_refresh" // outcome: ok, offline, update_only, not_supported, timeout, failed, not_found
	// Disk health (#149): a read of a server's disk health or of a disk's
	// history.
	CodeDiskHealthRead = "disk_health_read" // what: server or disk, device
	// Disk usage (#151): a read of per-disk I/O, per-service I/O or space.
	CodeDiskUsageRead = "disk_usage_read" // what: server, disk or ranking
	// Plugin Host API permission denial (#1019, ECO-2, ECO-4).
	CodePluginPermissionDenied = "plugin_permission_denied" // op, permission, reason
	CodePluginGrantsApproved   = "plugin_grants_approved"
	CodePluginEffectUndone     = "plugin_effect_undone" // op, inverse_op, target_id
	// Moving the database (#124).
	CodeDatabaseMigration         = "database_migration"          // from, to
	CodeDatabaseMigrationVerified = "database_migration_verified" // from, to, rows, tables
	CodeDatabaseMigrationFailed   = "database_migration_failed"   // the reason is in the hub's log

	// Backups made from the dashboard (#418).
	CodeBackupCreated    = "backup_created"    // size, tables
	CodeBackupDownloaded = "backup_downloaded" // size
	CodeBackupFailed     = "backup_failed"     // the reason is never a system text: see the log

	// Kept, scheduled and pre-update backups and the restore from the
	// dashboard (#651).
	CodeBackupKept             = "backup_kept"              // kind, file, tables, size
	CodeBackupKeptFailed       = "backup_kept_failed"       // kind
	CodeBackupDeleted          = "backup_deleted"           // file
	CodeBackupScheduleChanged  = "backup_schedule_changed"  // enabled, time, keep, passphrase: kept, set or removed
	CodeBackupRestoreRequested = "backup_restore_requested" // file, time, version
	CodeBackupRestoreFailed    = "backup_restore_failed"    // file, reason

	// Packages of the operating system (#451).
	CodeAptRefreshStarted = "apt_refresh_started" // servers
	CodeAptApplySecurity  = "apt_apply_security"  // servers
	CodeAptApplyAll       = "apt_apply_all"       // servers
	CodeAptApplySelected  = "apt_apply_selected"  // servers (never the package names, #711)
	CodeAptRefreshed      = "apt_refreshed"       // upgradable, security
	CodeAptUpgraded       = "apt_upgraded"        // upgradable, security (what is left)
	CodeAptFailed         = "apt_failed"          // op, detail: the helper's own text, English
	CodeAptFinishedDone   = "apt_finished_done"   //
	CodeAptFinishedFailed = "apt_finished_failed" //
	CodeAptFinishedStop   = "apt_finished_stopped"
)

type codeKey struct{}

type codeValue struct {
	code string
	args map[string]string
}

// WithCode returns a context that makes the next audit entry written with it
// carry a code and arguments (key, value, key, value...). It exists so that
// the parts of the hub that record through Record (update, fleet, rollout) can
// pass a code without a change to their small interfaces.
func WithCode(ctx context.Context, code string, kv ...string) context.Context {
	args := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		args[kv[i]] = kv[i+1]
	}
	return context.WithValue(ctx, codeKey{}, codeValue{code, args})
}

func codeFrom(ctx context.Context) (string, map[string]string) {
	v, _ := ctx.Value(codeKey{}).(codeValue)
	return v.code, v.args
}

// RecordCode is Record with a code and arguments (key, value, ...).
func (s *Service) RecordCode(ctx context.Context, actor, event, target, detail, code string, kv ...string) {
	s.audit(WithCode(ctx, code, kv...), actor, event, target, detail)
}

func encodeArgs(args map[string]string) string {
	if len(args) == 0 {
		return ""
	}
	b, err := json.Marshal(args)
	if err != nil {
		return ""
	}
	return string(b)
}

func decodeArgs(s string) map[string]string {
	if s == "" {
		return nil
	}
	var m map[string]string
	if json.Unmarshal([]byte(s), &m) != nil || len(m) == 0 {
		return nil
	}
	return m
}

// WithCodeArgs is WithCode with the arguments already in a map.
func WithCodeArgs(ctx context.Context, code string, args map[string]string) context.Context {
	cp := make(map[string]string, len(args))
	for k, v := range args {
		cp[k] = v
	}
	return context.WithValue(ctx, codeKey{}, codeValue{code, cp})
}
