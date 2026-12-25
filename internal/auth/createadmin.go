package auth

import (
	"context"
	"database/sql"
	"log/slog"
	"time"
)

// EventBackupRestored is the audit event that `regulus restore` writes as the
// first entry of the restored hub.
const EventBackupRestored = "backup_restored"

// The audit events of a backup made from the dashboard (#418). None carries the
// passphrase.
const (
	// EventBackupCreated: the file was made (its size and tables are the detail).
	EventBackupCreated = "backup_created"
	// EventBackupDownloaded: the whole file was sent to the browser.
	EventBackupDownloaded = "backup_downloaded"
	// EventBackupFailed: the file could not be made.
	EventBackupFailed = "backup_failed"
	// EventBackupDeleted: retention deleted a kept backup (#651).
	EventBackupDeleted = "backup_deleted"
	// EventBackupScheduleChanged: the schedule or its passphrase changed (#651).
	EventBackupScheduleChanged = "backup_schedule_changed"
	// EventBackupRestoreRequested: a restore from the dashboard was checked and
	// staged; the hub restarts to apply it (#651).
	EventBackupRestoreRequested = "backup_restore_requested"
	// EventBackupRestoreFailed: the restore mode did not restore it; the hub
	// runs on its previous data (#651).
	EventBackupRestoreFailed = "backup_restore_failed"
)

// The audit events of moving the database to the other backend (#124). None
// carries the target's password.
const (
	// EventDatabaseMigrationStarted: the checks passed and the copy started.
	EventDatabaseMigrationStarted = "database_migration_started"
	// EventDatabaseMigrationVerified: the copy is complete and verified.
	EventDatabaseMigrationVerified = "database_migration_verified"
	// EventDatabaseMigrationFailed: the copy or its verification failed; the
	// target is as it was (the reason is in the hub's log).
	EventDatabaseMigrationFailed = "database_migration_failed"
	// EventDatabaseMigrationCancelled: the person left the maintenance mode
	// without switching.
	EventDatabaseMigrationCancelled = "database_migration_cancelled"
	// EventDatabaseSwitchPrepared: the switch was confirmed and prepared for
	// regulus db switch.
	EventDatabaseSwitchPrepared = "database_switch_prepared"
	// EventDatabaseMoved: a switch made while the hub was stopped was recorded
	// at the next start (#944).
	EventDatabaseMoved = "database_moved"
)

// RecordRestore writes the audit entry of a restore: when the backup was made
// (backupTime) and by which release (version). The actor is the console.
func RecordRestore(ctx context.Context, db *sql.DB, log *slog.Logger, backupTime time.Time, version string) {
	s := &Service{store: store{db: db}, log: log, now: time.Now, failures: map[string]*failure{}}
	when := backupTime.UTC().Format(time.RFC3339)
	s.RecordCode(ctx, ConsoleActor, EventBackupRestored, "", "restored from a backup made "+when+" by Regulus "+version, CodeBackupRestored, "time", when, "version", version)
}

// CreateFirstAdmin creates the first admin account straight in the database,
// for a server where no browser can reach the dashboard (`regulus hub
// create-admin`, and the console's first run). It follows the rules of
// RecoverAdmin: whoever can read and write the data directory owns the hub, so
// the one-time setup token is not asked, and the account is refused when the
// hub already has any account (ErrSetupDone). The password must pass the same
// checks as the dashboard's setup. It does not start a session.
//
// A hub that is running keeps its setup token in memory until it restarts;
// the token no longer works, because the setup form is refused as soon as an
// account exists.
func CreateFirstAdmin(ctx context.Context, db *sql.DB, username, password string, log *slog.Logger) (User, error) {
	s := &Service{store: store{db: db}, log: log, now: time.Now, failures: map[string]*failure{}}
	username = normalizeUsername(username)
	if err := validateCredentials(username, password); err != nil {
		return User{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	user, err := s.store.createFirstAdmin(ctx, username, hash, s.now())
	if err != nil {
		return User{}, err
	}
	s.log.Info("admin account created", "user", user.Username)
	s.RecordCode(ctx, ConsoleActor, EventSetup, user.Username, "first admin (create-admin command)", CodeCreateAdminCommand)
	return user, nil
}

// The audit events of the alerts (#415, docs/alerts.md). The hub records
// alert_opened and alert_resolved itself, with the actor "system"; the other
// two are a person's.
const (
	EventAlertOpened       = "alert_opened"
	EventAlertResolved     = "alert_resolved"
	EventAlertAcknowledged = "alert_acknowledged"
	EventAlertDismissed    = "alert_dismissed"
	EventAlertRuleChanged  = "alert_rule_changed"
	// EventAlertChannelChanged: a delivery channel was made, changed, deleted or
	// tested (#650). The detail names the fields that changed, never a secret.
	EventAlertChannelChanged = "alert_channel_changed"
	// EventAlertDeliveryFailed: a message about an alert could not be delivered
	// to a channel after its last try (#414).
	EventAlertDeliveryFailed = "alert_delivery_failed"
	// EventNotifyRelayDropped: notifications an app or a node published were
	// dropped (#729). Never their content.
	EventNotifyRelayDropped = "notify_relay_dropped"
	// EventFeaturesChanged: hub feature switches were changed (#1138).
	EventFeaturesChanged = "features_changed"
	// EventAppsBindChanged: default app port bind address was changed (#988).
	EventAppsBindChanged = "apps_bind_address_changed"
	// SystemActor is the actor of an event nobody did: the hub's own evaluation.
	SystemActor = "system"
)
