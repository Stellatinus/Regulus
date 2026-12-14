# Updates: a PostgreSQL hub is not refused without a backup (#383)

- **Status:** decided
- **Issues:** #383
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #994
- **Moved from:** `docs/decisions.md`, "Updates: a PostgreSQL hub is not refused without a backup (#383)" (#990)

A hub on PostgreSQL can have its program replaced but not its database put back (the helper cannot copy a server). The question left over from #247 was whether the helper should refuse to update such a hub unless the request says "I have a backup". **Decision: no, it stays the administrator's call.** Reasons:

- The risk exists only when a release has a **strict** migration (one an older program refuses). The project's rule is that a release's migrations are expand-only, a test fails for one that is not, and `TestPreviousReleaseServesOnTheCurrentSchema` (CI) runs the real previous release on the migrated schema (#383). A strict migration is a deliberate, listed exception and belongs in the release notes.
- A confirmation on every update, whatever its migrations, teaches administrators to tick it. The automatic mode applies updates with nobody there to tick, so the rule would either block automatic updates on PostgreSQL or have an exception that defeats it.
- The Updates page already says what a rollback does not restore on PostgreSQL ([Updates](../../../updates.md#what-a-rollback-puts-back-and-what-it-does-not)).

**Revisit** when the first strict migration is planned: the release that carries it can make the helper refuse on PostgreSQL unless the request names the backup, because only then is the refusal about a real risk. Until then no code changes.
