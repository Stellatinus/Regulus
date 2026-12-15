# Versioning: contracts instead of modules (#227)

- **Status:** decided
- **Issues:** #227
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ARCH-2, ARCH-1, UPD-2, ENG-4
- **Moved from:** `docs/decisions.md`, "Versioning: contracts instead of modules (#227)" (#990)

The maintainer asked whether Regulus should be split into more modules (for example a separate, long-lived communication module) to make downloads smaller and parts last longer. Decision: **one executable, and a list of contracts, each versioned and checked on its own** ([versioning.md](../../../versioning.md)). The reasons are now ARCH-2 (a part lasts because its contract does not change, not because it is a separate file) and ARCH-1 (one file, one signature, one install path, and a compatibility matrix that is the short list of contracts instead of every pair of modules). Plugins are the exception, since they are released separately (ARCH-1; [plugins](../../../plugins/README.md)).

CI now runs `buf breaking` against `main` (`make proto-breaking`), and golden files of protocol 1 messages are decoded by today's code (`internal/protocol/testdata/v1`; UPD-2, ENG-4). The golden files were written by the code of this pull request, while the protocol is still at version 1 and no field has changed number or type since the first release; they freeze that state from now on, they are not bytes captured from an old binary. The agent now checks that the protocol version the hub picks is one it speaks.
