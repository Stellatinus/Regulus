# Agents: `regulus agent set-hub` and hub recovery when the hub's address changes (#455, split into #974–#978)

- **Status:** decided
- **Issues:** #455, #974, #978
- **Date:** 2026-12-13 (first in git history)
- **Principles:** SEC-3, ENG-5
- **Moved from:** `docs/decisions.md`, "Agents: `regulus agent set-hub` and hub recovery when the hub's address changes (#455, split into #974–#978)" (#990)

Only the agent connects, and it trusts its hub by the fingerprint of the hub's CA (`pki.PinnedClientTLS`), not by the address. So pointing an enrolled agent at another address is safe and needs no new enrollment. `regulus agent set-hub HOST:PORT` (`cmd/regulus/agent_set_hub.go`) does it in three steps: a TLS handshake with the pinned CA (`Credentials.CheckHub`, which sends nothing but the handshake), then `hub:` written into `agent.yaml` by `config.SetAgentHub` (comments kept, replaced in one step, owner and mode kept, an IPv6 address quoted), then a restart of `regulus-agent.service` when run as root. A refused address changes nothing; `--no-check` is for a hub that is off now. Unit tests with a real TLS listener signed by a real CA and by another; not run on a real agent.

The split of the rest of #455 into #974–#978 is in [its own file](0455-hub-recovery-split-into-974-978.md).
