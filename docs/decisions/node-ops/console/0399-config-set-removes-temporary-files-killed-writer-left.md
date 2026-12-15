# `config set` removes the temporary files a killed writer left (#399)

- **Status:** decided
- **Issues:** #399
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ECO-5, ENG-5
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **`config set` removes the temporary files a killed writer left (#399).** `writeConfig` writes `.config-*` and renames it; a `kill -9` or a power cut between the two leaves a full copy of the configuration. The next write deletes the `.config-*` regular files in the same directory that are older than ten minutes and have the owner of `config.yaml`. A younger one may belong to a writer that is still running, so it stays. Mode `0600` until the rename is unchanged.
