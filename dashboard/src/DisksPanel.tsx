import { useCallback } from "react";
import { fetchAgentDisks, type Disk } from "./api";
import { formatBytes } from "./format";
import { useT } from "./i18n";
import { useApiList } from "./useApiList";
import { Notice, StatusBadge, Table } from "./components";
import { DiskHealth } from "./DiskHealth";

// DisksPanel is what the core shows of a server's physical disks while the
// Disks plugin is not installed: the device, the name of the disk, its size
// and whether it is reported now. Nothing else on purpose: the identity of a
// disk, its serial number, conflicts and the moves of disks between servers
// belong to the plugin (#497), which draws them in its own tab. It is only
// rendered for a role with inventory.read, and the hub refuses the requests
// of anyone else.
export function DisksPanel({ serverId }: { serverId: string }) {
  const t = useT();
  const loadDisks = useCallback(
    (signal: AbortSignal) => fetchAgentDisks(serverId, signal),
    [serverId],
  );
  const [disks] = useApiList(loadDisks);

  return (
    <section className="panel" aria-labelledby="disks-heading">
      <h3 id="disks-heading">{t("servers.disks.title")}</h3>
      {disks.kind === "loading" && <p>{t("servers.disks.loading")}</p>}
      {disks.kind === "error" && (
        <Notice kind="error">
          {t("servers.disks.loadError", { message: disks.message })}
        </Notice>
      )}
      {disks.kind === "ready" &&
        (disks.items.length === 0 ? (
          <p>{t("servers.disks.none")}</p>
        ) : (
          <Table
            rows={disks.items}
            rowKey={(d: Disk) => d.key + d.agent}
            columns={[
              { key: "device", header: t("servers.disks.column.device"), className: "mono", render: (d) => d.device },
              { key: "disk", header: t("servers.disks.column.disk"), render: (d) => [d.vendor, d.model].filter(Boolean).join(" ") || "-" },
              { key: "size", header: t("servers.disks.column.size"), render: (d) => (d.size_bytes ? formatBytes(d.size_bytes) : "-") },
              {
                key: "state",
                header: t("servers.disks.column.state"),
                render: (d) =>
                  d.present ? (
                    <StatusBadge state="ok">{t("servers.disks.state.ok")}</StatusBadge>
                  ) : (
                    <StatusBadge state="off">{t("servers.disks.state.absent")}</StatusBadge>
                  ),
              },
            ]}
          />
        ))}
      {disks.kind === "ready" && disks.items.length > 0 && <DiskHealth serverId={serverId} disks={disks.items} />}
    </section>
  );
}
