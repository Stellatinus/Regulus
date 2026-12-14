# Agents: `regulus agent set-hub` and hub recovery when the hub's address changes (#455, split into #974–#978)

- **Status:** partly done
- **Issues:** #455, #974, #978
- **Date:** 2026-12-13 (first in git history)
- **Principles:** to be filled in by #997
- **Moved from:** `docs/decisions.md`, "Agents: `regulus agent set-hub` and hub recovery when the hub's address changes (#455, split into #974–#978)" (#990)

Only the agent connects, and it trusts its hub by the fingerprint of the hub's CA (`pki.PinnedClientTLS`), not by the address. So pointing an enrolled agent at another address is safe and needs no new enrollment. `regulus agent set-hub HOST:PORT` (`cmd/regulus/agent_set_hub.go`) does it in three steps: a TLS handshake with the pinned CA (`Credentials.CheckHub`, which sends nothing but the handshake), then `hub:` written into `agent.yaml` by `config.SetAgentHub` (comments kept, replaced in one step, owner and mode kept, an IPv6 address quoted), then a restart of `regulus-agent.service` when run as root. A refused address changes nothing; `--no-check` is for a hub that is off now. Unit tests with a real TLS listener signed by a real CA and by another; not run on a real agent.

**Decisions splitting #455 (2026-12-13):** `#455` is closed and its remaining scope is split into five tracked issues:

- **Router-managed hostnames/DNS deprioritized:** relying on router DHCP/DNS names ties node reachability to the router (replacing or compromising the router affects managed nodes). Mandatory mTLS CA pinning combined with TUI recovery and LAN discovery is the primary path.
- **Agent TUI recovery, mismatch detection and standard reset (#974, M4):** `regulus agent set-hub` remains the CLI fallback, while the agent TUI gets full parity — interactive hub address testing/saving (no-op on failure, unlimited retries), explicit distinction between *hub unreachable* and *wrong hub / CA mismatch* (tampering warning), and an explicit, confirmed **standard node reset** (stops the service and wipes enrollment credentials/config, leaving the package installed).
- **Agent secured mode — internal encryption (#975, M4, design):** on top of mandatory mTLS CA pinning, encrypt/authenticate the agent's internal data directory and `agent.yaml` so out-of-band manual edits are detected and rejected, and edits happen exclusively via the `sudo`-protected TUI (with room for a future TUI second factor).
- **LAN auto-discovery and hub update maintenance notice (#976, M4, design):** manual LAN discovery is always available in the TUI; automatic background LAN discovery activates for agents on the same network after **5 minutes** of unannounced outage, while a hub planning an update notifies connected agents first so they hold on the saved IP for a **3-minute** grace window. Discovered candidates are untrusted hints verified with mTLS CA pinning, and must align with redundant/backup hub failover and failback (#103, #108, #110).
- **Guided hub migration (#977, M4, design):** pushing a new hub address from the hub to its agents happens only inside an explicit guided migration (Web GUI and TUI), covering (1) address/IP/hostname migration and (2) primary-to-backup hub node switch with mutual approval, sequential per-agent handoff under primary authority, and administrator choice to keep the old primary as backup or demote it to a standard agent (extends #109).
- **Hard reset / full disk wipe (#978, Backlog):** overwrite non-OS disk sectors with `1`s, erase, then `0`s; parked in Backlog for later design.
