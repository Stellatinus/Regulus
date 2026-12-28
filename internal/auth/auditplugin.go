package auth

// EventPluginPermissionDenied is recorded whenever a plugin call is refused
// because the permission was not requested by the manifest or not approved by
// an administrator (#1019, ECO-2, ECO-4, SEC-12).
const EventPluginPermissionDenied = "plugin_permission_denied"

// EventPluginGrantsApproved and EventPluginEffectUndone record an
// administrator's approval of a plugin's folder grants (#1127) and the undoing
// of one of its effects (#1128).
const (
	EventPluginGrantsApproved = "plugin_grants_approved"
	EventPluginEffectUndone   = "plugin_effect_undone"
)
