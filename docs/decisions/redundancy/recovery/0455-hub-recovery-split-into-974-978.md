# Hub recovery when the hub's address changes: #455 split into #974–#978 (2026-12-13)

- **Status:** partly done
- **Issues:** #455, #974, #975, #976, #977, #978
- **Date:** 2026-12-13
- **Principles:** SEC-3, NODE-7, NODE-2, UPD-1
- **Split from:** [Agents: `regulus agent set-hub` and hub recovery when the hub's address changes](0455-agents-regulus-agent-set-hub-hub-recovery-when.md) (#997)

What is done: #974 (the agent TUI's `h` and `x`, `regulus agent reset`, the `mismatch` state; `cmd/regulus/agent_reset.go`, `internal/console/agentview.go`; not run on a real machine, see [verified systems](../../../verified-systems.md)). #975, #976 and #977 are proposed designs ([secured mode](../../security/pki/0975-agent-secured-mode-internal-encryption-integrity-protection.md), [LAN discovery](../discovery/0976-agent-lan-auto-discovery-hub-planned-update-notice.md), [guided migration](../migration/0977-guided-hub-migration-address-ip-migration-primary-backup.md)); #978 is in the Backlog.

**Decisions splitting #455 (2026-12-13):** `#455` is closed and its remaining scope is split into five tracked issues:

- **Router-managed hostnames/DNS deprioritized:** relying on router DHCP/DNS names ties node reachability to the router (replacing or compromising the router affects managed nodes). Mandatory mTLS CA pinning combined with TUI recovery and LAN discovery is the primary path.
- **Agent TUI recovery, mismatch detection and standard reset (#974, M4):** `regulus agent set-hub` remains the CLI fallback, while the agent TUI gets full parity — interactive hub address testing/saving (no-op on failure, unlimited retries), explicit distinction between *hub unreachable* and *wrong hub / CA mismatch* (tampering warning), and an explicit, confirmed **standard node reset** (stops the service and wipes enrollment credentials/config, leaving the package installed).
- **Agent secured mode — internal encryption (#975, M4, design):** on top of mandatory mTLS CA pinning, encrypt/authenticate the agent's internal data directory and `agent.yaml` so out-of-band manual edits are detected and rejected, and edits happen exclusively via the `sudo`-protected TUI (with room for a future TUI second factor).
- **LAN auto-discovery and hub update maintenance notice (#976, M4, design):** manual LAN discovery is always available in the TUI; automatic background LAN discovery activates for agents on the same network after **5 minutes** of unannounced outage, while a hub planning an update notifies connected agents first so they hold on the saved IP for a **3-minute** grace window. Discovered candidates are untrusted hints verified with mTLS CA pinning, and must align with redundant/backup hub failover and failback (#103, #108, #110).
- **Guided hub migration (#977, M4, design):** pushing a new hub address from the hub to its agents happens only inside an explicit guided migration (Web GUI and TUI), covering (1) address/IP/hostname migration and (2) primary-to-backup hub node switch with mutual approval, sequential per-agent handoff under primary authority, and administrator choice to keep the old primary as backup or demote it to a standard agent (extends #109).
- **Hard reset / full disk wipe (#978, Backlog):** overwrite non-OS disk sectors with `1`s, erase, then `0`s; parked in Backlog for later design.
