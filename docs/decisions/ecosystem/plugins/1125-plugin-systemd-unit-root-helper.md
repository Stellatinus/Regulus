# Plugins: running each plugin as a systemd unit under its own user (#1125)

- **Status:** decided
- **Issues:** #1125, #267, #1055
- **Date:** 2026-12-22
- **Principles:** ECO-2, ARCH-3, ARCH-4, UPD-1, SEC-7, ENG-1

## What was decided

Per [0267-plugin-isolation-without-containers.md](0267-plugin-isolation-without-containers.md), hub plugins now run under a dedicated systemd template unit `regulus-plugin@.service` instead of being spawned directly by the hub process:

- **Template unit (`packaging/regulus-plugin@.service`):** enforces `NoNewPrivileges=yes`, empty capability bounding/ambient sets, `ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp=yes`, `PrivateDevices=yes`, `InaccessiblePaths=/var/lib/regulus /etc/regulus`, `StateDirectory=regulus-plugins/%i`, `RestrictAddressFamilies=AF_UNIX`, and default resource limits (`MemoryMax=256M`, `CPUQuota=100%`, `TasksMax=64`, `IOWeight=100`). Installed idempotently by `regulus host-sync` (UPD-1).
- **Per-plugin drop-in (`internal/plugin/systemd.go`):** sets `User=regulus-p-<8hex>` / `Group=regulus-p-<8hex>`, `ExecStart=`, `RestrictAddressFamilies=` (adding `AF_INET AF_INET6` only when approved), `ReadOnlyPaths=` / `ReadWritePaths=` from approved folder grants (refusing forbidden host paths), and resource limits.
- **Root helper operations (`internal/plugin/helper_ops.go`):** `plugin.start`, `plugin.stop`, `plugin.restart` accept only an installed plugin ID, re-check it against the plugins directory, write the drop-in, and call `systemctl` (ARCH-3, ARCH-4).
- **Supervisor & escape hatch (`internal/plugin/supervisor.go`, `internal/config/config.go`):** `Supervisor` calls the root helper by default; the legacy direct-exec mode runs only when `plugins.isolation: none` is set in `config.yaml`, with a loud warning (SEC-7).

## What is not verified

- Full systemd unit confinement (`ProtectSystem=strict`, `InaccessiblePaths`, `systemd-sysusers` user creation) on a live Linux host with systemd (ENG-1; tracked in #1131).
