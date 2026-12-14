# Release levels and numbers (2026-12-02)

- **Status:** decided
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-12-02
- **Principles:** to be filled in by #991
- **Moved from:** `docs/decisions.md`, "Release levels and numbers (2026-12-02)" (#990)

The maintainer defined what the levels and the three parts of a version mean: [release-levels.md](../../../release-levels.md). Alpha is a build that passed the basic local tests and is advised to nobody; beta is an alpha with the fixes that allow real testing; stable is a beta after its fixes. Major changes are a set of agreed changes everyone is advised to take, minor is substantial stable features most people can do without, tiny is quality of life. A feature that plugins come to depend on goes into a major. Open: a GitHub Pages site for Regulus (#666); a store that checks a minimum Regulus version (#667); a test on a real lab (#668). The wording of the warning about servers on a more stable level than the hub was rewritten the same day (the dashboard no longer says "aggiornarli ne abbassa il livello"; it says that updating is not recommended and offers to force the move). A hub updated from a version older than #487 shows no warning about its own move to a less stable level, because the old dashboard and the old hub do not have it ([Updates](../../../updates.md)).
