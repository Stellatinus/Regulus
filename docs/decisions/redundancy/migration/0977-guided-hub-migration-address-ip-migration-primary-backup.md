# Guided hub migration: address/IP migration and primary-to-backup switch (#977, design)

- **Status:** proposed
- **Issues:** #977
- **Date:** 2026-12-13 (first in git history)
- **Principles:** to be filled in by #997
- **Moved from:** `docs/decisions.md`, "Guided hub migration: address/IP migration and primary-to-backup switch (#977, design)" (#990)

*Status: proposed design (no code yet).* Refines and extends #109 (Part 2: planned switch with minimal downtime) and #105 (promoting a node). The hub pushes a new hub address to its agents **only** inside an explicit, guided migration workflow—never ad hoc. See also [Hub redundancy](../../../hub-redundancy.md#7-changing-the-active-hub-109-977).

- **Two explicit migration types:**
  1. **Address / IP / Hostname migration:** the same hub moves to a new IP or hostname. Pre-flight verifies the new listener address is reachable and presents the hub's CA. The hub instructs connected agents sequentially via an add-only proto command (`MigrateHubRequest` carrying `new_address`, `migration_id`, `term`). Each agent verifies the target with `Credentials.CheckHub` (**mandatory mTLS CA pin, never bypassed**), writes `hub:` atomically (`config.SetAgentHub` or sealed writer #975), reconnects, and acknowledges. On failure, that agent keeps its old address untouched and reports the reason to the wizard.
  2. **Hub node migration (primary-to-backup switch):** promotes a redundant/backup hub to become the new primary hub:
     - **Mutual approval:** requires explicit administrator approval (with step-up auth) on **both** the primary hub and the backup hub via a short-lived single-use migration token (expires after 15 minutes).
     - **Controlled quiesce and subordinate sequential handoff:** after pre-sync checks (replication lag, compatible release series, CA/certificate chain), the primary pauses/quiesces agent streams **one by one** (draining in-flight metrics and commands so no data is lost) and hands each agent over to the backup hub. Throughout the transfer, the backup hub remains **subordinate** to the primary so authority is unambiguous (zero split-brain) until every reachable agent is moved and verified on the backup.
     - **Final delta and term bump:** once all reachable agents are confirmed on the backup (offline agents are recorded for recovery via reconnect / LAN discovery #976), the primary sends the final delta, compares checksums, and commits the handoff by raising `term` (`term + 1`).
     - **Role finalization (administrator choice):** after the switch is verified, the administrator explicitly chooses whether the old primary becomes the **backup/redundant hub** or wipes its hub state and demotes to a **standard agent** (package stays installed).
     - **Rollback:** before the final term bump, aborting cancels the migration and returns any already-moved agents to the primary (which retained authority throughout); after the term bump, the new primary is authoritative and the old primary is fenced from accepting writes.
- **Backwards compatibility (`docs/versioning.md`):** all migration commands are strictly add-only proto fields; older agents that lack support are flagged in the pre-flight checklist as requiring manual `sudo regulus` (`h`) or `regulus agent set-hub`.
- **Guided UX (Web GUI primary + TUI, bilingual EN/IT):** both the Web GUI and the console TUI expose the same step-by-step wizard (type selection, pre-flight checks, mutual approval, live per-agent handoff status, abort/rollback, and post-migration role choice) in English and Italian.
