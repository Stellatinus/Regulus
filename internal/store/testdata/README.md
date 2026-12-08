# Test data of internal/store

`index.json` is a plugin index **made by `pluginctl index` of
[Stellatinus/Regulus-Plugins](https://github.com/Stellatinus/Regulus-Plugins)**
(its commit `6d31a8bf3941d80ebdf35664416b4a15517edfd8`), not written by hand, so
that a test fails when the tool that writes the index and the client that reads
it stop agreeing (#501). `fixture_test.go` reads it.

It was made from the files in `index-inputs/` (a list of releases as the GitHub
API gives it, the small files of each release, and a `yanked.txt`), which are
invented: the checksums are not those of real packages and the URLs name
releases that do not exist. They cover two plugins, a stable, a beta and an
alpha version, a yanked version, two architectures, a `provides`, a mandatory
and an optional `needs`, a `kind` and an `audience`.

To make it again (in a clone of regulus-plugins, in `tools/pluginctl`):

```sh
go run . index -releases <regulus>/internal/store/testdata/index-inputs/releases.json \
  -assets <regulus>/internal/store/testdata/index-inputs/assets \
  -yanked <regulus>/internal/store/testdata/index-inputs/yanked.txt \
  -repo Stellatinus/Regulus-Plugins -now 2026-12-01T09:00:00Z -valid-days 21 \
  -o <regulus>/internal/store/testdata/index.json
```

Make it again **when the format changes** (`docs/plugins/store.md`, "The index")
and say in that page that you did; update the commit above. Run the tests: a
change that one side does not follow fails `TestTheIndexOfRegulusPluginsIsAccepted`.
The tests that sign it do so with the virtual Sigstore of sigstore-go and the
identity the client pins; a real signature has not been checked on this file.

## `apps/`

`apps/index.json` is an **apps** index made by `appctl index` of
[Stellatinus/Regulus-Apps](https://github.com/Stellatinus/Regulus-Apps) (its
commit `b37cf6a9cf05b8b676de6988435d8278718cf583`), and `apps/ntfy_0.1.0-alpha.1.tar.gz` is the
package that `scripts/package-app.sh apps/ntfy` made at that commit, which the index
describes (its size and SHA-256 are the real ones; the URL names a release that does not
exist). `apps_test.go` reads both, so a test fails when `appctl index` and the client stop agreeing (#774).

To make them again, in a clone of Regulus-Apps (`$S` is an empty directory), with the
release list `$S/releases.json` (a release `app/ntfy/v<version>`, `prerelease: true`,
with one asset `ntfy_<version>.tar.gz` of the package's size) and the files that
`package-app.sh` writes next to the package in `$S/assets/app__ntfy__v<version>/`:

```sh
sh scripts/package-app.sh apps/ntfy $S/dist
cd tools/appctl && go run . index -releases $S/releases.json -assets $S/assets \
  -repo Stellatinus/Regulus-Apps -now 2026-12-01T09:00:00Z -valid-days 21 -o <regulus>/internal/store/testdata/apps/index.json
```

Then copy the package, update the size, the checksum and the commit here and in
`apps_test.go`, and copy the package's `app.yaml` to `internal/apps/testdata/ntfy-app.yaml`.
The tests that sign the index do so with the virtual Sigstore and the identity the client pins for
`regulus-apps`; a real signature has not been checked on it.
