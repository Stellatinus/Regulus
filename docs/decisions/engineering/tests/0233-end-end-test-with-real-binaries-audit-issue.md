# An end-to-end test with the real binaries (audit issue #233)

- **Status:** decided
- **Issues:** #233
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #992
- **Moved from:** `docs/decisions.md`, "An end-to-end test with the real binaries (audit issue #233)" (#990)

- **A Go test, not a shell script.** `internal/e2e` drives the processes from Go, so it can also act as a misbehaving agent over the real listener (a Hello with another protocol version, a certificate from another CA or expired) with the project's own `pki` and generated client, which a shell script could not without extra tools. `scripts/smoke.sh` stays for the packaged binary (dashboard, console, configuration, admin reset) and keeps its short enroll-and-revoke check.
- **Run on every pull request, in its own job.** Gated by `REGULUS_E2E=1` so that `go test ./...` stays fast; `make e2e` and the CI job `e2e` set it, and the job fails if the test was skipped. It takes about 30 seconds after the build; the binary is built with `-race` and a data race in any process fails the test.
- **The agent listener has a fixed port per run** (a free port picked by the test), because a restarted hub on port 0 would get another port and the agent would have nowhere to reconnect.
- **The agent of the previous release (#341).** `TestAgentOfAnOlderRelease` downloads the newest published release's agent (checked against `checksums.txt`, not its signature) and runs it against a hub of this source built with `-X main.version=<old minor + 1>` and `<old minor + 2>`: the first admits it as `behind` and shows its metrics, the second admits it to an update-only session. Run against `v0.2.0-alpha.1` in the cloud session that wrote it. It is the one test that needs the network, so it skips with its reason when it cannot get a release, and CI accepts that one skip as a warning; a skip anywhere else still fails the job. Run in `make e2e` it adds about a minute (two builds with the race detector).
- **Not covered,** listed in [development.md](../../../development.md#end-to-end-test-hub-and-remote-agent): an update over the stream (a hub binary trusts only the project's Sigstore identity, so a test cannot give it a signed release; it would need a seam in the verifier that a test binary has and a release binary does not), an expired hub CA, PostgreSQL, systemd.
