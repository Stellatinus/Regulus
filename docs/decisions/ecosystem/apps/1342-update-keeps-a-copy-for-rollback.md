# Apps: an update keeps a copy of the data for the rollback (#1342)

- **Status:** decided
- **Issues:** #1342
- **Date:** 2026-12-28
- **Principles:** UPD-5, UPD-2, ENG-5, ECO-3

## Decision

1. **Copy before the update.** The app is stopped and its volumes are copied, keeping each file's owner and mode. An app that cannot be stopped or copied is not updated.
2. **A failed update goes back.** The copy is moved back in place of the volumes the new version touched. If that fails, the copy stays and the app is not started.
3. **A successful update keeps one copy**, in `.rollback-snapshot`, until the next successful update. It costs as much disk as the app's volumes.
4. **A rollback restores that data, or is refused** (`UPD-5`). The newer data is renamed to `.replaced-by-rollback-*` and is never deleted by Regulus.
5. **A copy left by an interrupted update stops further updates** until an administrator has checked the data and removed it (`ENG-5`).
6. **Older agents** do not report `supports_app_rollback` and are never asked to roll back (`UPD-2`).
