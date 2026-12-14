# The Store section (#793, with #584, #475)

- **Status:** proposed
- **Issues:** #793, #584, #475
- **Date:** 2026-12-06 (first in git history)
- **Principles:** to be filled in by #1001
- **Moved from:** `docs/decisions.md`, "The Store section (#793, with #584, #475)" (#990)

- **Proposed:** the dock's **Services** section is renamed **Store** and opens on the catalogue; **Installed** is a view of it (today's "Installed services"); a bar offers **Apps, Plugins, Automations, Installed**; the store has filters and a search bar with room for an assistant. **Why:** plugins add functions and do not belong under "services"; one place for the three kinds avoids three stores (the question of #475).
- **Fix to do now, whatever the rename:** on Installed, Apps and Automations are section titles like Plugins, not a card (#794).
- **Open:** routes and the redirect of old `#/plugins` addresses; the Italian names; one list component or three; what the indexes must carry for filters (Regulus-Apps#8).
