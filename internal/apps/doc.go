// Package apps is the first slice of the apps of docs/apps.md (#288): the
// manifest of an app and its validator (#410), the check for a container
// runtime and the installation of Docker (#737), custom apps (#738) and the
// lifecycle on the hub's own machine (#739) and on any connected node (#748).
//
// It does, in the hub's process (Service): parse and validate a manifest (a
// Compose file with the one extra key x-regulus, whose requests are checked:
// the range of Regulus versions, the address to publish at, the CPU and memory
// limits and how a backup reads the data), report what it asks for and what is
// refused, say whether Docker and its Compose plugin are there, and leave a
// request for the root helper.
//
// It does, as the root helper (Helper, run by `regulus apps-apply`): take one
// request that names one operation of a closed list (runtime.install,
// apps.refresh, app.install, app.start, app.stop, app.restart, app.update,
// app.remove), validate the manifest again, verify any staged Store signed index
// and package checksum/size against the pinned Regulus-Apps identity (#807),
// write the app's directory under the apps directory, and run `docker compose`
// on it. On `app.update` (#805), it keeps `app.yaml.prev` and `state.json.prev`,
// waits for container health checks when declared (`WaitHealthy`), and
// automatically restores the previous manifest and state if the updated
// containers fail to start or become healthy. The hub and the agent never get
// the Docker socket; only the helper talks to the runtime.
//
// It also reads a public GitHub repository for an automated app (#810,
// GitHub, Analyze): it finds the Compose file, the Dockerfiles it builds and an
// env example, lists the components and turns every variable into a field, and
// RenderAutomated writes the Compose file from the person's values (including
// optional WebPort/WebPath emitted as `x-regulus.publish`, #893). That file is
// then an ordinary custom app, checked by the same validator. It reads files and
// runs none, sends no credential to GitHub (a private repository looks missing)
// and does not build: a service with only a build section waits for an image.
// Registry (registry.go) resolves each image to the digest of its manifest, with
// timeouts and size bounds, and says "not resolved" when it cannot read one; it
// never writes a digest it did not compute from bytes a registry gave (#1183).
//
// For a remote node the hub's Service is only a view (Read, Send): the node's
// agent reports the same overview (the hub attaches the node's peer address for
// the Open button, #893) and carries each request (including staged Store index
// and package bytes) to the helper of its machine, which is this same code run
// with the node's data directory.
//
// It also keeps the per-app tokens of the app API (#1103, TokenStore): a random
// token for one app on one node, stored only as a hash, replicated, revocable
// and refused when its node is revoked; and it can write the token and a CA
// certificate as read-only files (WriteAppCredentialsFiles). Nothing calls Issue
// or that writer yet: installing an app gives it no token. The HTTP API itself
// is internal/hub (app_api.go), not this package.
//
// It does not: know any app (what an app is, its settings and its defaults are
// described in Regulus-Apps and reach a hub through the store's index), read the
// catalog directly (the store client of #465 does), pull an image by anything
// other than what the manifest says, open a firewall port, publish through a
// reverse proxy, create networks shared between apps, or ask for resources or
// optional secrets in a dialog (the issues #744 to #749 are the designs for
// those). A manifest that asks for privileged mode, the host network, a device,
// the runtime's socket, a host path or a build is refused as a whole.
package apps
