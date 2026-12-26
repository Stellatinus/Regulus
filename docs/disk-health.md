# Disk health: S.M.A.R.T. and its history (#149)

Part of the inventory epic (#147), after the disk identity of [Disks](disks.md) (#148). Each server reads the S.M.A.R.T. data of its physical disks with `smartctl`, and the hub keeps it as a **long history per disk**, by the disk's identity key, so the history follows a disk that moves to another server. Nothing here predicts a failure: the dashboard shows what the drive reported and a straight trend line through it.

## Reading S.M.A.R.T. needs root, so it is off until an administrator allows it

Most drives answer S.M.A.R.T. only to root (an ioctl on the device node), and the agent runs as an unprivileged user. Regulus does **not** give the agent the privilege. A root helper with a **fixed operation** reads the disks:

- the agent asks the unified root helper (`regulus root-helper`, a local socket) for `disk.smart_read`, which runs where the node's configuration has `smart: true`;
- where that helper is not there, refuses (no `smart: true`) or is an older one that does not know the operation, the agent writes `request.json` with the single operation `smart.read` in `<data dir>/smart-read/` (`/var/lib/regulus-agent/smart-read` on an agent, `/var/lib/regulus/smart-read` for the hub's own server) and a systemd path unit, if enabled, starts `regulus smart-read` as root;
- either way root lists the disks itself from `/sys/block` (only names like `sda`, `vda`, `xvda`, `hda`, `nvme0n1`; at most 64; no partition, loop, RAM or device-mapper device), runs `smartctl --json=c --xall --nocheck=standby /dev/<name>` for each, from a fixed path (`/usr/sbin/smartctl`, `/usr/bin/smartctl`, `/sbin/smartctl`, `/usr/local/sbin/smartctl`), with a fixed `PATH`, `LC_ALL=C`, 30 seconds a disk, at most 512 KiB of output a disk and 8 MiB in all;
- the agent, unprivileged, **parses** the output (`internal/smart`): root never parses anything a drive sent.

The request names no device, no option and no path; the helper refuses any other operation. The service of the path unit is sandboxed (`ProtectSystem=strict`, `PrivateNetwork`, `PrivateTmp`, `ProtectHome`, `NoNewPrivileges`, `CapabilityBoundingSet=CAP_SYS_RAWIO CAP_SYS_ADMIN CAP_DAC_OVERRIDE`, `DevicePolicy=closed` with `DeviceAllow` for disk devices only, `MemoryDenyWriteExecute`, `SystemCallFilter=@system-service`, writes only to its own directory).

**Reading is off until an administrator turns it on** on each server: install smartmontools (`sudo apt install smartmontools`), then add `smart: true` to `/etc/regulus/agent.yaml` (a server with an agent) or `/etc/regulus/config.yaml` (the hub's own server) ([Configuration](configuration.md)).

A server turned on the earlier way keeps working after an update: the package, `install.sh` and `regulus host-sync` install the path units **without enabling them**, and where `regulus-agent-smart.path` (`regulus-smart.path` on the hub's server) was enabled it is still used. `systemctl disable --now` takes that back. Until either is on, the server reports its disks' identity and size only.

## What a server reports

The agent reads every **15 minutes** (and once after it starts) and sends a `SmartReport` (agent protocol 1, `AgentMessage` field 11, its own `smart_version` 1; [Versioning](versioning.md)) only when it changed, and again after each reconnection. The report says first whether the reading works on that server (`state`):

| State | Meaning | Shown in the dashboard |
|---|---|---|
| `ok` | the helper ran | the disks |
| `no_helper` | the unit file is not on the machine | run `sudo regulus host-sync` |
| `not_granted` | neither `smart: true` nor the path unit is on | how to turn it on |
| `smartctl_missing` | the helper found no `smartctl` | install smartmontools |
| `helper_failed` | the helper failed or its answer could not be read | the message |
| `not_reported` | the hub has nothing: an agent older than #149, or one that has not sent it yet | "does not report disk health", never "healthy" |

For each disk, `status`: `ok` (read), `no_smart` (a disk that has none: a virtual disk, most USB bridges), `standby` (asleep: `--nocheck=standby` does not wake it) or `error`, with the overall verdict (`passed`, `failed`, or none) and the **values the drive reported, each with its source**:

| Metric | Sources |
|---|---|
| `power_on_hours`, `power_cycles` | `smartctl:power_on_time.hours`, `smartctl:power_cycle_count` (smartctl's own reading for every protocol); a SAS drive's start-stop cycles otherwise |
| `temperature_celsius` | `smartctl:temperature.current` (smartctl's reading, not the raw attribute 194, whose upper bytes are vendor data) |
| `reallocated_sectors`, `reported_uncorrectable`, `pending_sectors`, `offline_uncorrectable`, `crc_errors` | ATA attributes 5, 187, 197, 198, 199 (`ata:<id>`, raw and normalized); for SAS, `reallocated_sectors` is the grown defect list (`scsi:grown_defect_list`) |
| `wear_leveling` | ATA 177, 231 or 233; the dashboard draws the **normalized** value (100 is new), because vendors use the raw value differently |
| `lbas_written` | ATA 241, in logical blocks of the reported `logical_block_size` |
| `percentage_used`, `available_spare`, `available_spare_threshold`, `critical_warning`, `media_errors`, `data_units_written`, `unsafe_shutdowns` | the NVMe health log (`nvme:<field>`) |
| `gigabytes_written`, `uncorrected_read_errors`, `uncorrected_write_errors`, `uncorrected_verify_errors` | the SAS error counter log (`scsi:error_counter_log...`) |

A value the drive does not report is **absent**, never zero. A drive whose serial in `smartctl`'s answer is not the serial the agent read from `/sys` is reported as an `error` (the device was renamed between the two readings), so a value is never stored under another disk's history. Every string is cleaned of control characters and cut to a length; numbers are clamped.

## What the hub keeps

The hub stores the report in the writer of `seen.go`, never on the agent's stream, at most one report a minute per connection (migration 0029, expand-only; [Database](database.md)):

- `smart_agents`: each server's last state;
- `smart_disks`: each disk's last reading, by identity key (a disk that is not identifiable has the per-server slot key `slot:<agent>:<device>`, as in [Disks](disks.md));
- `smart_samples`: the history, **one sample per disk every `disk_health_interval`** (default `1h`, from `15m` to `24h`), for **`disk_health_retention`** (default `3650d`, ten years; at least `30d`). Samples older than **90 days are thinned to one a day**. A sample is a few hundred bytes (the values as JSON): with the defaults a disk keeps about 2,200 samples for its last 90 days and 365 for each year before (not measured on a real database).

Both settings are in `config.yaml` or the environment (`REGULUS_DISK_HEALTH_INTERVAL`, `REGULUS_DISK_HEALTH_RETENTION`) and the console ([Configuration](configuration.md)), and are read at start. The backup includes the three tables.

## API and audit

- `GET /api/agents/{id}/smart`: the state and the last reading of each disk of a server.
- `GET /api/disks/smart/history?key=&from=&to=&points=`: the history of one disk by identity key (`points` 2 to 5000, default 500; more samples are picked evenly, the newest always kept).

Both need **`inventory.read`** (a serial identifies hardware; no new permission). Every read is written to the audit log as `disk_health_read` (group Nodes), with the server as the target and the device, never the identity key, which can hold a serial. Details in [HTTP API](http-api.md).

## In the dashboard

Under **Physical disks** on the page of a server, **Disk health (S.M.A.R.T.)**: why there is no health when the server cannot read it, then each disk's verdict, hours of use and temperature, and a **Show** button that opens the disk's history as charts (wear, bytes written, temperature, the error counters that were reported), each with its source and a straight trend line. Bytes written are derived only where the unit is known (NVMe units of 512,000 bytes, ATA 241 times the block size, SCSI gigabytes). English and Italian.

## Limits, and what is not verified

- **Not verified on a real disk.** The parser is tested against fake `smartctl` JSON for a SATA HDD, a SATA SSD (with ATA device statistics), NVMe, SAS, a USB bridge without S.M.A.R.T., a virtual disk, a disk in standby and hostile or oversized output; the helper against a fake `/sys/block` and a fake `smartctl`; the hub on SQLite only. The units' sandbox has not run under systemd. A `[Test]` issue is needed.
- The agent reads every 15 minutes whatever the hub's interval; the hub's setting decides what is **stored**.
- The Disks plugin's tab still has no health (a read operation of the plugin's door is not added).
- No alert on a value; no self-test can be started.
