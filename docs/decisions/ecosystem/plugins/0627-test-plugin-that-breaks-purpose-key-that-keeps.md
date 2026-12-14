# A test plugin that breaks on purpose, and a key that keeps it out of the store (#627)

- **Status:** partly done
- **Issues:** #627
- **Date:** 2026-12-01 (first in git history)
- **Principles:** to be filled in by #1001
- **Moved from:** `docs/decisions.md`, "A test plugin that breaks on purpose, and a key that keeps it out of the store (#627)" (#990)

The fixture `plugins/example-broken` takes its failure mode from a **file in its data directory** (read at every Health call, so `unhealthy` can be put right without a restart), because a plugin's page cannot call its own program yet: the buttons of the issue are a page that lists the modes and a script that sets one. To make it **impossible to publish by mistake** the manifest has a `test_only` key: the name must say *(test only)* (checked by `Validate`) and the store's root helper refuses such a package (`test_only`, in `checkUnpacked`), so the protection is in the program that installs, not only in a list. The refusal in the *index builder* is in the other repository (regulus-plugins) and is not done here.
