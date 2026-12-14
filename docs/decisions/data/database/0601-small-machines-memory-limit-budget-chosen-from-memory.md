# Small machines: a memory limit and a budget chosen from the memory (#601)

- **Status:** decided
- **Issues:** #601
- **Date:** 2026-12-01 (first in git history)
- **Principles:** ARCH-8, UPD-6, UPD-1, ENG-2
- **Moved from:** `docs/decisions.md`, "Small machines: a memory limit and a budget chosen from the memory (#601)" (#990)

At start the hub reads the memory it may use (`internal/sysmem`: the smaller of `/proc/meminfo` MemTotal and the cgroup limit, v2 then v1) and, when `GOMEMLIMIT` is not set, gives the runtime a **soft limit of 70%** (floor 48 MiB): a soft limit only makes the collector work harder near it, it never kills the process. The default of `metrics_budget` is the smaller of 256 MiB and a sixteenth of that memory (floor 16 MiB), a **default**: a value in the file, the environment or a flag is never replaced (UPD-6), so an installation that set it is unchanged and no `host-sync` step is needed for these two. **Not decided here, and why:** SQLite `synchronous`. `NORMAL` under WAL cannot corrupt the database but a power cut can lose the last commits; that is fine for metric buckets and heartbeats and **not** for users, certificates and audit events, and a pragma cannot be set per transaction, so the choice is between a second connection for the history and fewer commits. It needs the write-rate measurement of the `[Test]` issue first; `synchronous` stays at its default (FULL) until then. The installer preset for small machines also waits for those numbers.
