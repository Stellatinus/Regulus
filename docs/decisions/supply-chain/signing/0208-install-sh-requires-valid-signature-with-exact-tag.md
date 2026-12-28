# install.sh requires a valid signature, with the exact tag identity (#208)

- **Status:** decided
- **Issues:** #208, #1050
- **Date:** 2026-11-28 (first in git history; updated 2026-12-28 for #1050)
- **Principles:** SEC-8, SEC-7, UPD-4, ENG-1
- **Moved from:** `docs/decisions.md`, "install.sh requires a valid signature, with the exact tag identity (#208)" (#990)

- **Required by default.** `install.sh` downloads `checksums.txt.sigstore.json` and stops when it is missing or invalid. The old behaviour (a warning and success when cosign was absent, which is the normal case on a fresh Ubuntu) made the signature optional exactly where it matters: `checksums.txt` and the `.deb` come from the same origin, so the checksum alone proves nothing about who built them. The opt-out is explicit: `--allow-unsigned` or `REGULUS_ALLOW_UNSIGNED=1`, which says so loudly (SEC-7). `--require-signature` stays accepted and does nothing, so old commands keep working (UPD-4).
- **The exact identity (SEC-8).** Both ways of checking use `release.yml@refs/tags/v<version>`, as the hub does, not `release.yml@.*` (any ref, any branch): a signature a workflow run made on another ref is refused. The documents and `.goreleaser.yaml` show the same.
- **Who checks (#1050, SEC-8).** `cosign` if it is installed; otherwise an already-installed `regulus` binary on the machine (`regulus verify-release --tag vX checksums.txt bundle`, e.g. during an upgrade). `install.sh` never extracts `usr/bin/regulus` from the package being installed to verify itself. On a fresh machine without `cosign`, `install.sh` refuses and explains how to install `cosign` (or pass `--allow-unsigned`).
- **Transport.** `curl --proto '=https' --tlsv1.2` (`wget --https-only`) for every download, including the release lookup; `--base-url` must be `https://` unless `--insecure-base-url` is given for a test server (SEC-7).
- **Tested** with stubs in `scripts/test-install.sh` (missing, invalid and wrong-tag signatures, through cosign, through an existing `regulus`, and refusal when neither is present) and in Go (`cmd/regulus/verify_release_test.go`, the identity itself in `internal/update/signature_test.go`). **Not verified** on a real Ubuntu with a real signed release (`[Test]` issue).
