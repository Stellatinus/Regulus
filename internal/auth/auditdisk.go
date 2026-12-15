package auth

// The audit event of disk health (#149): every read of the S.M.A.R.T. health
// of a server's disks, or of the history of one disk, as the disks epic asks
// (#147). The actor is the user; the target is the server.
const EventDiskHealthRead = "disk_health_read"

// The audit event of disk lifecycle and metadata edits (#150).
const EventDiskLifecycleEdit = "disk_lifecycle_edit"

// The audit event of disk usage and per-service I/O reads (#151).
const EventDiskUsageRead = "disk_usage_read"
