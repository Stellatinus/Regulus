# Updates: an optional GitHub token for the release list (#447)

- **Status:** decided
- **Issues:** #447
- **Date:** 2026-11-30 (first in git history)
- **Principles:** SEC-6, SEC-8, UPD-1, UPD-6
- **Moved from:** `docs/decisions.md`, "Updates: an optional GitHub token for the release list (#447)" (#990)

**Decision:** the hub can be given a GitHub token, `REGULUS_UPDATES_GITHUB_TOKEN`, and sends it as `Authorization: Bearer` to the release API it is configured with (`GitHubSource.BaseURL`) and to no other host. **Why:** anonymous requests share 60 an hour per IP address; on shared CI runners, behind a NAT or an office proxy the limit is often used up already (the hub answers `502 update_upstream`), and in CI that made `TestUpdateOfAnOlderAgentOverMTLS` skip, so the update of an older agent was often not exercised at all. **Choices:**
- **Environment only, like the database password and the Prometheus token** (SEC-6) (`updates.github_token` is a setting marked secret: masked in `regulus config` and the console, refused by `config set`, never written to the file). A file under the data directory was the other option in the issue; the environment file already has the right mode and owner, and no new place for a secret exists.
- **Only to the API (SEC-6).** The source sends the header only on the request for the list; the code that downloads archives and `checksums.txt` is a different client that never receives it. A redirect to another host (or from https to http) has the header removed, and the redirect limit of the client is kept.
- **The token is a rate-limit helper and plays no part in trust.** Trust is the Sigstore signature of `checksums.txt` and the checks of the update contract (SEC-8). A stolen, wrong or revoked token can only make the list unreachable. It needs no scopes (the repository is public).
- **The e2e test passes `GITHUB_TOKEN` to the hub it starts**; it now skips for the rate limit only when there is no token, and with one a refusal is a failure.
**An existing installation** (UPD-1) needs nothing added by the update: the setting is optional and empty by default, and an administrator who wants it adds one line to `/etc/regulus/regulus.env`, which an update never touches. **Not verified:** a real hub against the real GitHub API with a token; the unit tests use a local server and the CI e2e job is the first real run.
