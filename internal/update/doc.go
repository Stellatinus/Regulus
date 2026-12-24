// Package update finds, downloads, verifies and installs new releases of
// Regulus. The hub drives it; the privileged step runs in a separate process.
//
// The pieces, in the order a release goes through them:
//
//   - source.go, fetch.go: ask the release source what is newest on the chosen
//     channel and download files.
//   - signature.go: verify the checksums and the Sigstore signature of a
//     release.
//   - tuf_relay.go: the Sigstore TUF metadata that the hub relays to agents
//     without internet, and the agent's verification of it from the TUF root
//     in its own binary. The root helper does not use it yet (#1124).
//   - index.go: the signed index of releases (latest.json): verify it, refuse
//     a replayed or expired one, and notice a release the list leaves out.
//   - policy.go: the local limits (channel, major version) the root helper
//     enforces on what it installs. The hub reads the same file, as far as its
//     user can, only to refuse a download or a request the helper would refuse
//     (Manager, Options.Policy); it never decides in the helper's place, and
//     the helper's refusal is marked as the server's own policy
//     (ApplyResult.Refused).
//   - stage.go: keep verified archives in a local cache.
//   - manager.go: Manager, the entry point. It holds the settings (mode:
//     manual, download or automatic; channel; maintenance window), checks for
//     releases, downloads, and asks for the installation.
//   - apply.go, installer.go: the handover to the root helper. The hub writes
//     a request naming a version into a directory it owns; a systemd path unit
//     starts `regulus update-apply`, which checks everything again, installs,
//     and rolls back if the new version does not come up healthy. On a hub
//     with SQLite it keeps a copy of the database before the swap and puts it
//     back with the old program when the new version migrated the schema
//     (pending.go also settles an update that the helper did not finish:
//     Recover after a killed helper, RecoverBeforeStart and then Recover when
//     the machine starts after a power cut).
//   - hostrepair.go: the same handover for repairing the host (units,
//     directories and settings this version needs and the machine lacks): the
//     request carries ids from internal/hostsync's check, and the step that
//     systemd runs unsandboxed after the helper does the repair.
//   - version.go, compat.go: version parsing and the rule of which agent
//     versions a hub accepts.
//
// Updating the agents in waves is done by package hub (rollout.go), using the
// release files this package stages.
package update
