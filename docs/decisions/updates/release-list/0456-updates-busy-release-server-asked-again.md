# Updates: a busy release server is asked again (#456)

- **Status:** decided
- **Issues:** #456
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #994
- **Moved from:** `docs/decisions.md`, "Updates: a busy release server is asked again (#456)" (#990)

GitHub's API answers 502, 503 or 504 now and then for a few seconds. `GitHubSource` asks again after 2 and then 5 seconds for those three answers only; any other error (a refusal, a rate limit, a 404, a network error) is reported at once as before. Two retries at most per page, because each one counts against the 60 anonymous requests an hour. Unit tests only.
