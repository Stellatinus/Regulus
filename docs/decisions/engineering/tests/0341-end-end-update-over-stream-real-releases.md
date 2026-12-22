# The end-to-end test installs a published release on an older published agent (#341)

- **Status:** decided
- **Issues:** #341, #384
- **Date:** 2026-12-22
- **Principles:** ENG-4, SEC-8

**Decision:** `make e2e` updates the real agent of an older release to the highest published release over mTLS, in a normal session and in an update-only one, and installs it with that old binary's own `update-apply`.

- **The releases are verified before they run.** The test uses the hub's verifier (`update.SigstoreVerifier`, the release workflow of this repository at that tag) on `checksums.txt` and then checks the archive. A download that does not verify fails the test.
- **No seam in the binaries.** The helper asks systemd to restart the service through `systemctl`, found on `PATH`, so the test puts a script of that name first. It accepts only a unit that does not exist and leaves the restart to the test. Rejected: a flag or variable in the binary for another service manager or another signer, which release binaries would then carry.
- **The helper runs as root,** directly or through `sudo -n`, with its data, state, binary and policy paths in temporary directories. Without root the installation is skipped with its reason; with `CI` set it fails instead.
- **`--recover` is not run:** it runs `host-sync` on the machine that runs the test. What it does is tested in `internal/hostsync`; the units need a real machine (#81).
