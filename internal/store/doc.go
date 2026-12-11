// Package store is the plugin store's client (docs/plugins/store.md): it reads
// the signed index of each source, checks it, says for every plugin version
// whether this hub can run it, and installs, updates and removes plugins.
//
// It does, on the hub: parse and validate an index of format 1 (a format it
// does not speak, an index that has expired and one older than the last
// verified are refused), verify its Sigstore signature through a Verifier (an index signed by any
// identity other than the one pinned for its source is refused, with a message
// that names both; the official identity is one constant),
// filter versions by the channel a source is followed on, check each version
// against this Regulus (its release, the plugin API range) and this machine
// (an artifact for its os and arch), build the catalogue that GET /api/store
// serves, and, for install, update and remove (Installer), pick the version,
// download the package, check its size and SHA-256 against the signed index,
// stage it and ask the root helper. While it waits it keeps where the operation
// is (Progress: downloading with a percentage, then the step the helper says it
// is in) for GET /api/store/progress; the record is in memory and a finished
// one is dropped after a minute.
//
// It also reads the signed index of the sources of apps (apps.go: format 1 with
// the key apps, the source regulus-apps built in with its own pinned identity),
// lists their apps in the catalogue alongside per-server installation status and
// ready node counts (`installations`, `app_nodes`, #892), and downloads the
// package of an app, checks its size and SHA-256 against the signed index and
// returns both the verified `app.yaml` (`AppPackage`) and the raw staged signed
// index, Sigstore bundle and `.tar.gz` bytes (`StageApp`, #807) for installing
// or updating via `internal/apps` (#805). `AppVerifier` (`apps_verify.go`)
// runs inside `regulus apps-apply` on the hub and remote nodes to re-verify the
// staged index signature, anti-rollback index timestamp in `StateDir`, and
// package size/SHA-256 before `docker compose` touches the filesystem.
//
// It does, as the root helper (Applier, run by `regulus plugin-apply`): verify
// the signed index and the package again, refuse an unsafe package, unpack it
// into <plugins dir>/<id>/<version>/, switch the link current, record the
// source in source.json, remove a plugin, or repair a plugin directory the store cannot act on (repair.go: Diagnose says what is wrong, the helper fixes what is safe and the hub reinstalls from the signed source what is not; a plugin put there by hand is never removed). It also says which step it is in
// (verifying, installing, removing) in progress.json, for information only: a
// failure to write it never stops a change.
//
// It does not: run a plugin (internal/plugin), decide who may ask (the hub does
// that with a permission and a recent proof of the password), test a plugin after
// installing it, roll back plugins, pin a version, check the requirements between
// plugins, update plugins or apps automatically (the automatic schedule), or add
// a source from the dashboard. The plugin helper does not check that an index is
// not older than the last one the hub verified; `AppVerifier` enforces
// index freshness locally via `StateDir`.
package store
