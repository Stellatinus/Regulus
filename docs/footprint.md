# Footprint of a node on the hub

What does one more node cost the hub? This page has the measurements (memory, CPU and disk of the hub with 0 to 40 real remote agents), the **method** used to take them, the script that repeats them (`scripts/measure-footprint.sh`), and what the numbers do not say. It feeds the footprint work of #606 and the "supported minimum hardware" of #103; the real-hardware checks are the `[Test]` issue #605.

> **Status: measured on one amd64 machine, over loopback. Nothing here ran on a Raspberry Pi or on any ARM machine.** The shape of the cost (what grows with the number of nodes, and why) carries over; the absolute numbers on a Pi are to be measured with the same script.

## In short

| What one more node costs | Measured | Notes |
|---|---|---|
| **Hub memory (RSS)**, history full | **~0.9 MB** per node | 0.85 MiB (20 nodes) and 0.91 MiB (40 nodes) after about 480 reports per node, see [Steady state](#steady-state-history-full-1-s-interval-7-minutes). At the default interval an hour is 360 reports, so a full hour is estimated at about 0.7 MB (**estimate, not measured**) |
| **Hub memory**, first minutes | **not resolved** | a few minutes at the default interval do not fill the history, and the start-up and enrollment peak of the Go heap (10 to 40 MB, handed back to the system late) is larger than the cost of a node; see [the first table](#default-interval-10-s-short-settling-the-session-cost-only) |
| **Hub CPU** | about 0.005 % of one core per node at the default interval (10 s) | 40 nodes: ~0.25 % of one core; at a 1 s interval ~1.25 %, so about 0.03 % per node |
| **Hub data directory** (SQLite) | ~50 to 77 KB per node in the first 6 to 7 minutes | metric history rows and the enrollment record; the rate at steady state, and the writes per hour a Pi's SD card sees, are **not measured** |
| **On the node itself**: `regulus agent` | **~33 MB RSS**, ~0.01 to 0.13 % of one core | not a cost of the hub, but of the machine the agent runs on |

So, once their history is full, two nodes cost the hub **about 2 MB**, and 40 nodes about **36 MB**: the hub went from ~44 MiB with its built-in agent only to ~80 MiB with 40 more (steady-state run). A machine's total memory figure (for example the 523 MiB of 7.2 GiB shown by a system monitor) is the whole system, not Regulus: to see Regulus alone, read the RSS of its process (see [Measure your own hub](#measure-your-own-hub)).

## What is measured, and why memory grows

The hub keeps the **last hour of reports of every node in memory** (`metrics_budget`, default 256 MiB for all nodes together; see [Configuration](configuration.md) and [the decision](decisions.md)). A report costs about 1.3 KB on the wire and, by the estimate the budget uses, four times that plus 256 bytes in the Go heap. At the default report interval of 10 s an hour is 360 reports per node. A node also holds a session (its goroutines, TLS buffers, the stream state).

That is why the cost per node **depends on how long the node has been connected**: it grows for the first hour and then stays flat, because older reports leave. A short test (a few minutes at 10 s) never fills the history and shows only the session. **Do not quote a per-node figure from a run shorter than the history window**, or from one with the interval at its default and a few minutes of settling: the first table below is such a run, and it shows no usable trend (57, 97, 79 and 83 MiB for 0, 10, 20 and 40 nodes).

## Method

Everything is in `scripts/measure-footprint.sh`; the page describes what it does so that the numbers can be checked and repeated, or compared after a change (for example a `GOGC` or `GOMEMLIMIT` experiment).

1. **A real hub.** The real `regulus` binary runs as `hub` on loopback with a new data directory, SQLite, the **built-in agent on** (as in production) and the agent listener on. The first admin is created from the setup token in the log.
2. **Real agents.** For every node the script creates an enrollment token through the API (`POST /api/enrollment-tokens`), enrolls with `regulus agent --enroll-only` (own data directory, own key and certificate signed by the hub's CA) and starts `regulus agent` as a process of its own. Each node is a real mTLS gRPC connection that collects real host metrics and sends them at the hub's interval. All the agents report the same host, since they share the machine.
3. **Steps.** For each value of `STEPS` (default `0 10 20 40`, the number of **remote** agents; the built-in agent is always there) the script adds the missing agents, waits `SETTLE` seconds, and then samples the hub process **once a second for `WINDOW` seconds** from `/proc/<pid>/status` (`VmRSS`). It reports the **minimum and the median** of the samples, the CPU time of the hub over the window (`utime + stime` from `/proc/<pid>/stat`, as a percentage of one core), the number of threads, the average RSS and CPU of the agents, the number of agents the API reports as connected, and the size of the hub's data directory.
4. **Why minimum and median of RSS, not one reading.** Go gives memory back to the system late (the scavenger runs in the background), so the RSS of the same hub moves by 10 to 15 MB depending on when it is read: an early prototype read 61 MB with 5 nodes and 44 MB with 10. The minimum over a window is the closest to what the hub really holds; the median shows whether the window was steady. A short settling is **not** enough to beat the noise: right after nodes are enrolled (certificate signing allocates a lot) the heap peak is still resident, which is why the default-interval table below is not usable for memory. Use a long `SETTLE` (minutes, not seconds) and compare runs with the same settling.
5. **Why a 1 s interval for the steady state.** The history fills with reports, and one hour at 10 s takes an hour. `--metrics-interval 1s` (the minimum) sends ten times as many, so after 7 minutes every node has more than the 360 reports of a full hour at the default interval. The memory per node is then the steady-state value (or a little above it, with ~480 reports); the **CPU is not**: it is ten times what a default hub spends. The two runs are therefore read for different things: memory from the 1 s run, CPU from the default run.
6. **Sign in again before each step.** Creating an enrollment token needs a recent proof of identity ("step-up"); a run longer than a few minutes is otherwise refused with `403` when it adds the next agents. The script signs in again at the start of every step.

What the script does **not** do: connect a dashboard (no WebSocket stream, so no fan-out cost), run plugins or apps, use PostgreSQL, change the network (all loopback), or run on ARM.

### Repeating it

```sh
make build                          # or go build -o bin/regulus ./cmd/regulus
scripts/measure-footprint.sh bin/regulus
```

Useful settings (all in the header of the script):

```sh
# the memory of a full history, in 7 minutes instead of an hour
STEPS="0 20 40" SETTLE=420 WINDOW=60 METRICS_INTERVAL=1s scripts/measure-footprint.sh bin/regulus

# compare Go runtime settings: the variables are passed to the hub
GOGC=50 GOMEMLIMIT=48MiB scripts/measure-footprint.sh bin/regulus

# two measurements at once need different ports and, to be fair, one step each
BASE_PORT=19080 STEPS=40 scripts/measure-footprint.sh bin/regulus
```

`OUT=dir` keeps the data directory and the logs of the hub and of every agent. The agent listener is on `BASE_PORT + 363`.

For a **whole-hour** figure at the default interval, run `STEPS="0 40" SETTLE=3900` (a little over an hour) and compare the two lines; this is the measurement the estimate of 0.7 MB per node waits for.

### Measure your own hub

On a real installation, read the process, not the machine:

```sh
ps -o pid,rss,nlwp,cmd -C regulus          # RSS in KB of the hub (and of an agent run by hand)
systemctl status regulus-hub regulus-agent # the "Memory:" line is the service's cgroup, page cache included
```

`rss` is what the process holds in RAM. Take it at several times (a few minutes apart) and with a different number of nodes connected (**Servers** page), and use the smallest of the readings, for the reason in step 4 above. The cgroup figure of `systemctl status` includes file cache that the kernel gives back under pressure, so it reads higher.

## Results

Run on **2026-11-30**, `main` at `560b1ea`, Linux 6.18 amd64 (4 cores, 16 GB, no swap), Go 1.27.0. The binary was a plain `go build` of `./cmd/regulus` **without the dashboard** (`make dashboard` was not run; the embedded files are file cache, not heap, so they do not change the RSS in a way that matters here). SQLite, `GOGC` and `GOMEMLIMIT` unset. No dashboard connected.

### Default interval (10 s), short settling: the session cost only

`STEPS="0 10 20 40"`, `SETTLE=60`, `WINDOW=20`; it is the case in which the history is **not** full, so it reads the cost of the session and a few reports.

| Remote agents | Hub RSS min / median (MiB) | Hub CPU (% of one core) | Agent RSS avg (MiB) | Agent CPU avg (% of one core) | Data directory (KB) |
|---|---|---|---|---|---|
| 0 (built-in agent only) | 57.5 / 57.6 | 0.05 | n/a | n/a | 568 |
| 10 | 97.1 / 97.1 | 0.05 | 31.4 | 0.01 | 1020 |
| 20 | 79.3 / 79.4 | 0.10 | 31.5 | 0.02 | 1612 |
| 40 | 83.0 / 83.3 | 0.25 | 31.6 | 0.02 | 2572 |

**Reading it:** memory is **not** usable here. It goes up and down with the number of nodes (97 MiB with 10, 83 with 40) because the peak of enrolling nodes, and of the start of the hub, was still resident when the window was taken; the minimum and the median agree with each other because the whole window is inside that peak. This is the reason the steady-state run below exists, and the reason a first prototype that read 58 to 61 MB at 5 nodes and 44 MB at 10 looked like memory going **down** as nodes were added. **CPU is usable:** 0.05 % of a core for the hub alone, 0.25 % with 40 nodes, so about **0.005 % per node** at the default interval; an agent's own CPU is 0.01 to 0.02 % of a core.

### Steady state: history full (1 s interval, 7 minutes)

`METRICS_INTERVAL=1s SETTLE=420 WINDOW=60`, one hub per row, run side by side on the same machine with different ports. Each node had sent about 480 reports.

| Remote agents | Hub RSS min / median (MB) | Hub CPU (% of one core) | Agent RSS avg (MB) | Agent CPU avg (% of one core) | Data directory (KB) |
|---|---|---|---|---|---|
| 0 (built-in agent only) | 43.7 / 43.7 | 0.08 | n/a | n/a | 628 |
| 20 | 60.6 / 62.8 | 0.73 | 33.0 | 0.12 | 2132 |
| 40 | 79.9 / 79.9 | 1.25 | 32.9 | 0.13 | 3692 |

(MB = MiB = 1024 KiB; the CSV in KB is what the script prints.) From these:

- **Memory:** (60.6 − 43.7) / 20 = **0.85 MB** and (79.9 − 43.7) / 40 = **0.91 MB** per node. The two agree, so the growth is linear in the number of nodes for this range.
- **CPU, at a 1 s interval:** 0.73 % and 1.25 % of a core for 20 and 40 nodes: ~0.03 % per node at ten times the default report rate. At the default the run above shows ~0.005 % per node.
- **Threads:** 9 to 10 at any count of nodes. A node does not add an operating-system thread to the hub.
- **Disk:** the data directory grows by (3692 − 628) / 40 ≈ **77 KB per node in 7 minutes** (history rows in the 1-minute tier, the enrollment record and the certificate). It is **not** a steady-state rate: do not read it as KB per hour.

### Earlier prototype runs (kept for the noise)

The first runs of the measurement (a prototype of the script, 25 s of settling, one reading per step) gave hub RSS of 58 to 61 MB with 0 to 5 nodes and 44 to 47 MB with 10 to 40, and the same effect appears in the default-interval table. They also had a step of 60 agents refused with `403` (the step-up above); that is fixed in the script. The numbers are not used here.

## Reading it against the rest of the project

- **Issue #606** measured the idle hub at ~37 MB with zero remote agents (a release build, `-trimpath -s -w`). This page's 44 to 45 MB for the same case is a plain build, read at a different moment after start; the difference is within the noise of step 4 (the same hub read 44 and 58 MiB in two runs here) and of the build, and no claim is made about which is "right".
- **The metrics memory budget** (`metrics_budget`, 256 MiB, "a full hour for about 500 small hosts") is ~0.5 MB per host of history. The 0.9 MB measured per node is that plus the session and the runtime's own overhead on top of the heap (the Go heap is allowed to grow to twice its live size by default, `GOGC=100`). It is consistent with the budget, not in conflict with it.
- **`TestHubUnderRealLoad`** (#370, [Development](development.md)) measures the hub with 200 simulated agents and dashboards and found a few percent of one CPU. It did not claim a memory per connection, because the start-up peak hid it, as it hides it in this page's default-interval table; the steady-state run (a history that has filled, a long settling, minimum RSS over a window) is what gives the figure. 40 nodes here, 200 there: extrapolating linearly 200 nodes would be ~180 MB of hub RSS with a full hour at the default `metrics_budget`. That extrapolation is **not measured**.
- **Raspberry Pi class hubs** (#606, #604): at ~0.9 MB per node, a hub with a few dozen nodes adds a few tens of MB to the ~45 MB base, well inside 512 MB. What is open is the OS around it, the CPU of the handshakes on a slow core, and the SD card (#605).

## Where the runtime could be tuned (for later)

The numbers above are with Go's defaults. The knobs that exist, and what to compare with the script:

| Knob | Where | What to watch |
|---|---|---|
| `GOGC` (default 100; lower collects sooner and keeps the heap smaller) | environment of the hub | RSS min and median; CPU of the hub |
| `GOMEMLIMIT` (a soft ceiling; the runtime collects harder near it) | environment of the hub | RSS; CPU, since collection runs more often near the limit |
| `metrics_budget` (default 256 MiB, minimum 4 MiB) | [Configuration](configuration.md) | with the history capped, the per-node cost stops at the cap; shorter histories on a small machine |
| `metrics_interval` (default 10 s) | [Configuration](configuration.md) | the history fills with `1 hour / interval` reports per node, so a longer interval is a smaller history |

Issue #606 reported that `GOMEMLIMIT=48MiB`, `GOGC=50` and `metrics_budget=4MiB` at **idle** showed no visible difference (they are caps, not reservations). They matter with many nodes, which is the case this script can measure: run it with and without them, with `STEPS="0 40"` and a 1 s interval, and compare the two RSS columns.

## Not measured

- Any ARM machine, a Raspberry Pi, a slow core, an SD card (writes per hour), boot time, TLS and Argon2id times on a slow core (#605).
- The steady state at the **default** interval after a full hour, and anything past 40 nodes (the 200-node figure above is an extrapolation).
- A dashboard connected: each open dashboard adds a WebSocket stream and a fan-out of every report to it.
- PostgreSQL, plugins with a program (~11 MB each, #603), apps, the Wake-on-LAN sender role (#604).
- Different hosts per node: here every agent reports the same machine, so the reports are all of the same size. A node with many disks and interfaces sends larger reports (the hub keeps at most 32 filesystems and 16 interfaces per node, [Metrics](metrics.md)).
- Network cost: loopback has no latency, no loss and no bandwidth limit.
