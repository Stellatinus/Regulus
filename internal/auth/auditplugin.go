package auth

// EventPluginPermissionDenied is recorded whenever a plugin call is refused
// because the permission was not requested by the manifest or not approved by
// an administrator (#1019, ECO-2, ECO-4, SEC-12).
const EventPluginPermissionDenied = "plugin_permission_denied"
