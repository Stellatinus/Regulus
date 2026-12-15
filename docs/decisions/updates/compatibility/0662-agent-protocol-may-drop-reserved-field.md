# The agent protocol may drop a reserved field (#662)

- **Status:** decided
- **Issues:** #662
- **Date:** 2026-12-10 (first in git history)
- **Principles:** UPD-2, ARCH-2, ENG-4
- **Moved from:** `docs/decisions.md`, "The agent protocol may drop a reserved field (#662)" (#990)

- **The fields of the old plugin report are gone, and their numbers reserved.** `MetricsReport.plugins` (7), `plugins_enabled` (8) and the message `PluginStatus` were left in `agent.proto` by #566 because that session had no proto tools. They are removed now, with `reserved 7, 8;` and `reserved "plugins", "plugins_enabled";`. An agent of a previous release that still sends them does not break: protobuf reads them as unknown fields and the hub never looks at them, which is what "add only" means on the wire (UPD-2).
- **`buf breaking` now allows a deletion that is reserved.** The `FILE` category refuses every deleted field and message, reserved or not, which left two bad choices: keep a field nobody sends for ever, or weaken the check for everything. `proto/buf.yaml` uses `FIELD_NO_DELETE_UNLESS_NUMBER_RESERVED` and `FIELD_NO_DELETE_UNLESS_NAME_RESERVED` in place of `FIELD_NO_DELETE`, and excepts `MESSAGE_NO_DELETE`. What is enforced is what the contract needs (UPD-2): a number or a name may not come back, so a field may only be deleted once it is reserved. A message cannot be reserved in proto3; an agent proto is not read by a plugin, so deleting one breaks no outside code.
- **Nothing was reserved twice.** The tests that sent the old fields now send them as **unknown fields**, encoded as an older agent encoded them (`internal/hub/plugins_test.go`), so the compatibility path is tested instead of described (ENG-4).
