# Plugins are on the hubs only: the agent-side runtime is removed (#566)

- **Status:** partly done
- **Issues:** #566
- **Date:** 2026-12-01 (first in git history)
- **Principles:** ECO-2, UPD-4, UPD-2
- **Moved from:** `docs/decisions.md`, "Plugins are on the hubs only: the agent-side runtime is removed (#566)" (#990)

#496 decided that plugins are installed on the hubs only. The agent no longer runs a supervisor, `plugins_dir` in `agent.yaml` and `REGULUS_AGENT_PLUGINS_DIR` are accepted and **ignored with a warning** (UPD-4), the agent sends no `plugins` and no `plugins_enabled`, and the hub drops what an older agent still sends: `GET /api/plugins` has no `agents` list and the stream no longer pushes `plugins.changed` for an agent. An installation with an agent that has a `plugins_dir` needs nothing: after the update the agent logs the warning and the directory is left as it is (a person may delete it). **Not done:** the proto fields `plugins` (7) and `plugins_enabled` (8) of `MetricsReport` and the message `PluginStatus` stay in `agent.proto` instead of being `reserved`, because the cloud session that made this change has no `buf` or `protoc` to rebuild `internal/gen` (CI fails a proto change whose generated code is out of date); the follow-up is to reserve the two numbers and the names and run `make proto proto-check proto-breaking`. The supervisor still knows the `agent` role (`plugin.RoleAgent`), which a manifest may declare and which nothing starts.

**Since (checked 2026-12-14):** the fields 7 and 8 were removed and reserved in #662 ([The agent protocol may drop a reserved field (#662)](../../updates/compatibility/0662-agent-protocol-may-drop-reserved-field.md), commit `54ae49e`). The message `PluginStatus` is back in `agent.proto` and in `internal/gen` since a later merge (`d6057c5`), and nothing uses it, so the follow-up is not finished.
