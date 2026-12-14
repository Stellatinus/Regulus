# Fuzz tests for the /proc parsers and the network rates (audit issue #228)

- **Status:** partly superseded
- **Superseded by:** [Containers: the agent reads its cgroup limits (#325)](../../fleet/agents/0325-containers-agent-reads-cgroup-limits.md) (with #355), for the point "Not done"
- **Issues:** #228
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ENG-4, ENG-6, UX-2
- **Moved from:** `docs/decisions.md`, "Fuzz tests for the /proc parsers and the network rates (audit issue #228)" (#990)

- **Six fuzz targets, seeds in the code.** `FuzzParseCPUTimes`, `FuzzParseMemInfo`, `FuzzParseMounts`, `FuzzParseNetDev`, `FuzzUnescapeMount` (`internal/agent/collector_fuzz_test.go`) and `FuzzNetworkRate` (`internal/hub/rate_fuzz_test.go`). They check invariants, not exact values: busy time within the total and a CPU share between 0 and 100, used plus available equal to the total, one mount per device of a real filesystem, interfaces named, not `lo` and listed once, mount paths that decode back to what the kernel encoded, and network rates that are either absent (a counter went back, the interval cannot be trusted) or finite, non-negative and exact. Their seeds are `f.Add` calls, so every `go test` runs them; inputs a fuzzer finds go under `testdata/fuzz/<Target>`, or become a named unit test as below.
- **Nightly, not per pull request.** `.github/workflows/fuzz.yml` runs each target for 30 seconds every night (and by hand); `make fuzz` does the same locally. Fuzzing on every pull request would add minutes without finding much more.
- **What the fuzzers found, now fixed:** a `/proc/stat` line whose counters overflow 64 bits gave busy time larger than the total (now an error); a `/proc/meminfo` value in kB that does not fit in bytes wrapped to a small number (now skipped, and the old-kernel fallback sum saturates); `/proc/net/dev` lines without a name, or a name twice, were reported (now skipped: the hub pairs counters by name). None of these come from a real kernel. `unescapeMount` was suspected of mishandling an escape at the very end (`a\040`); it does not, and a test keeps it so.
- **Not done:** memory inside a container (cgroup v2, LXC) is still the host's. Both are left for separate issues. (Done since by #325 and #355: [Containers: the agent reads its cgroup limits](../../fleet/agents/0325-containers-agent-reads-cgroup-limits.md).)
