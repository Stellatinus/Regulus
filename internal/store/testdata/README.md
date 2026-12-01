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
