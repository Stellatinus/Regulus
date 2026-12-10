import { useCallback, useEffect, useState, type ReactNode } from "react";
import {
  ApiError,
  apiErrorText,
  fetchInventory,
  refreshInventory,
  type Inventory,
  type InventoryDevice,
  type InventorySection,
  type InventorySnapshot,
  type Num,
} from "./api";
import { useSession } from "./session";
import { formatAgo, formatBytes } from "./format";
import { useT, type MessageKey } from "./i18n";
import { Button, EmptyState, FactList, Notice, PanelBoundary, StatusBadge } from "./components";

type Section = "network" | "hardware" | "drivers" | "users" | "config";
const SECTIONS: Section[] = ["network", "hardware", "drivers", "users", "config"];

type State = { kind: "loading" } | { kind: "error"; message: string } | { kind: "ready"; inv: Inventory };

const num = (v: Num | undefined) => (v === undefined ? 0 : Number(v));
const dash = (v: ReactNode) => (v === undefined || v === null || v === "" ? "-" : v);

// InventoryPart is the Inventory tab of the node window (#62): what the
// server's agent read about the machine, as the hub keeps it (so it shows
// while the server is offline), with the time it was taken and a button to
// ask again. It is only drawn for a role with inventory.system, and the hub
// refuses anyone else. Every part says what could not be read, and an agent
// older than the inventory is said to be one.
export function InventoryPart({ agentId }: { agentId: string }) {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const [state, setState] = useState<State>({ kind: "loading" });
  const [section, setSection] = useState<Section>("network");
  const [busy, setBusy] = useState(false);
  const [refreshError, setRefreshError] = useState<string | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    fetchInventory(agentId, controller.signal).then(
      (inv) => setState({ kind: "ready", inv }),
      (err: unknown) => {
        if (controller.signal.aborted) return;
        if (err instanceof ApiError && err.status === 401) return expired?.();
        setState({ kind: "error", message: apiErrorText(t, err) });
      },
    );
    return () => controller.abort();
  }, [agentId, expired, t]);

  const refresh = useCallback(() => {
    setBusy(true);
    setRefreshError(null);
    refreshInventory(agentId).then(
      (inv) => {
        setState({ kind: "ready", inv });
        setBusy(false);
      },
      (err: unknown) => {
        setRefreshError(apiErrorText(t, err));
        setBusy(false);
      },
    );
  }, [agentId, t]);

  if (state.kind === "loading") return <div className="node-body single"><p>{t("servers.inventory.loading")}</p></div>;
  if (state.kind === "error")
    return (
      <div className="node-body single">
        <Notice kind="error">{t("servers.inventory.loadError", { message: state.message })}</Notice>
      </div>
    );
  const inv = state.inv;
  const snap = inv.snapshot;
  return (
    <div className="node-body single">
      <div className="ws-column">
        <div className="ws-section-head">
          <span className="ws-section-title">{t("servers.inventory.title")}</span>
          <div className="telemetry-controls">
            <span>
              {inv.collected_at
                ? t("servers.inventory.takenAt", { when: new Date(inv.collected_at).toLocaleString(), ago: formatAgo(inv.collected_at, undefined, t) })
                : t("servers.inventory.never")}
            </span>
            {inv.can_refresh && (
              <Button variant="primary" busy={busy} onClick={refresh}>
                {t("servers.inventory.refresh")}
              </Button>
            )}
          </div>
        </div>
        {refreshError && <Notice kind="error">{refreshError}</Notice>}
        {inv.state === "not_reported" && <Notice kind="warn">{t("servers.inventory.notReported")}</Notice>}
        {inv.state === "offline" && <Notice kind="info">{snap ? t("servers.inventory.offlineStored") : t("servers.inventory.offlineNone")}</Notice>}
        {inv.state === "reported" && !snap && <Notice kind="info">{t("servers.inventory.waiting")}</Notice>}
        {snap?.truncated && <Notice kind="warn">{t("servers.inventory.truncated")}</Notice>}
        {snap && (
          <>
            <div className="mini-seg" role="group" aria-label={t("servers.inventory.sections")}>
              {SECTIONS.map((s) => (
                <Button key={s} className="mini-seg-btn" aria-pressed={section === s} onClick={() => setSection(s)}>
                  {t(`servers.inventory.section.${s}` as MessageKey)}
                  <SectionMark sec={snap.sections?.find((x) => x.name === s)} />
                </Button>
              ))}
            </div>
            <SectionNotes sec={snap.sections?.find((x) => x.name === section)} />
            <PanelBoundary name={`inventory-${section}`}>
              {section === "network" && <NetworkView snap={snap} />}
              {section === "hardware" && <HardwareView snap={snap} />}
              {section === "drivers" && <DriversView snap={snap} />}
              {section === "users" && <UsersView snap={snap} />}
              {section === "config" && <ConfigView snap={snap} />}
            </PanelBoundary>
          </>
        )}
      </div>
    </div>
  );
}

function SectionMark({ sec }: { sec?: InventorySection }) {
  const t = useT();
  if (!sec || sec.state === "ok") return null;
  return (
    <>
      {" "}
      <StatusBadge state={sec.state === "unavailable" ? "failed" : "warn"}>{t(sec.state === "unavailable" ? "servers.inventory.state.unavailable" : "servers.inventory.state.partial")}</StatusBadge>
    </>
  );
}

const NOTE_CODES = ["not_found", "permission_denied", "needs_root", "needs_grant", "command_failed", "timeout", "truncated", "not_supported"];

// SectionNotes says, in the page's language, what could not be read.
function SectionNotes({ sec }: { sec?: InventorySection }) {
  const t = useT();
  const notes = sec?.notes ?? [];
  if (notes.length === 0) return null;
  return (
    <Notice kind={sec?.state === "ok" ? "info" : "warn"}>
      <ul>
        {notes.map((n, i) => (
          <li key={i}>
            {t("servers.inventory.note", {
              subject: n.subject ?? "",
              why: NOTE_CODES.includes(n.code ?? "") ? t(`servers.inventory.code.${n.code}` as MessageKey) : (n.code ?? ""),
            })}
            {n.detail ? <span className="mono"> ({n.detail})</span> : null}
          </li>
        ))}
      </ul>
    </Notice>
  );
}

// Table is a plain list of rows with a head, as the Physical disks panel
// draws one (table.cards); an empty list says so.
function Table({ head, rows, empty }: { head: string[]; rows: ReactNode[][]; empty?: string }) {
  const t = useT();
  if (rows.length === 0) return <EmptyState>{empty ?? t("servers.inventory.empty")}</EmptyState>;
  return (
    <table className="cards">
      <thead>
        <tr>
          {head.map((h) => (
            <th key={h}>{h}</th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.map((r, i) => (
          <tr key={i}>
            {r.map((c, j) => (
              <td key={j}>{dash(c)}</td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function Sub({ children }: { children: ReactNode }) {
  return <h4 className="ws-section-title">{children}</h4>;
}

function NetworkView({ snap }: { snap: InventorySnapshot }) {
  const t = useT();
  const n = snap.network ?? {};
  return (
    <>
      <FactList
        items={[
          { name: t("servers.inventory.hostname"), value: dash(n.hostname) },
          { name: t("servers.inventory.fqdn"), value: dash(n.fqdn) },
          { name: t("servers.inventory.dns"), value: dash((n.dns_servers ?? []).join(", ")) },
          { name: t("servers.inventory.search"), value: dash((n.dns_search ?? []).join(", ")) },
        ]}
      />
      <Sub>{t("servers.inventory.interfaces")}</Sub>
      <Table
        head={[t("servers.inventory.col.name"), t("servers.inventory.col.state"), t("servers.inventory.col.addresses"), t("servers.inventory.col.mac"), t("servers.inventory.col.mtu"), t("servers.inventory.col.speed"), t("servers.inventory.col.driver")]}
        rows={(n.interfaces ?? []).map((i) => [
          <span className="mono">{i.name}</span>,
          <StatusBadge state={i.state === "up" ? "ok" : i.state === "down" ? "off" : "warn"}>{dash(i.state)}</StatusBadge>,
          <span className="mono">{(i.addresses ?? []).join(" ")}</span>,
          <span className="mono">{i.mac}</span>,
          i.mtu,
          i.speed_mbps ? `${i.speed_mbps} Mbit/s` : "",
          i.driver || i.kind,
        ])}
      />
      <Sub>{t("servers.inventory.routes")}</Sub>
      <Table
        head={[t("servers.inventory.col.destination"), t("servers.inventory.col.gateway"), t("servers.inventory.col.interface"), t("servers.inventory.col.metric")]}
        rows={(n.routes ?? []).map((r) => [<span className="mono">{r.destination}</span>, <span className="mono">{r.gateway}</span>, r.interface, r.metric ?? 0])}
      />
      <Sub>{t("servers.inventory.listeners")}</Sub>
      <Table
        head={[t("servers.inventory.col.protocol"), t("servers.inventory.col.address"), t("servers.inventory.col.port"), t("servers.inventory.col.process"), t("servers.inventory.col.user")]}
        rows={(n.listeners ?? []).map((l) => [l.protocol, <span className="mono">{l.address}</span>, l.port, l.process ? `${l.process} (${l.pid})` : t("servers.inventory.notReadable"), l.user])}
      />
    </>
  );
}

function deviceRows(list: InventoryDevice[] | undefined) {
  return (list ?? []).map((d) => [
    <span className="mono">{d.slot}</span>,
    d.class_name,
    [d.vendor, d.product].filter(Boolean).join(" ") || <span className="mono">{`${d.vendor_id}:${d.device_id}`}</span>,
    d.driver,
  ]);
}

function HardwareView({ snap }: { snap: InventorySnapshot }) {
  const t = useT();
  const h = snap.hardware ?? {};
  const dmi = h.dmi ?? {};
  const gpus = (h.pci ?? []).filter((d) => d.class_name === "display");
  const devHead = [t("servers.inventory.col.slot"), t("servers.inventory.col.class"), t("servers.inventory.col.device"), t("servers.inventory.col.driver")];
  return (
    <>
      <FactList
        items={[
          { name: t("servers.inventory.cpu"), value: dash(h.cpu_model) },
          { name: t("servers.inventory.cores"), value: t("servers.inventory.coresValue", { sockets: h.cpu_sockets ?? 0, cores: h.cpu_cores ?? 0, threads: h.cpu_threads ?? 0 }) },
          { name: t("servers.inventory.memory"), value: num(h.memory_bytes) ? formatBytes(num(h.memory_bytes)) : "-" },
          { name: t("servers.inventory.swap"), value: num(h.swap_bytes) ? formatBytes(num(h.swap_bytes)) : "-" },
          { name: t("servers.inventory.gpu"), value: dash(gpus.map((g) => `${g.vendor_id}:${g.device_id}${g.driver ? ` (${g.driver})` : ""}`).join(", ")) },
          { name: t("servers.inventory.os"), value: dash(h.os_name) },
          { name: t("servers.inventory.kernel"), value: dash(h.kernel && `${h.kernel} (${h.arch ?? ""})`) },
          { name: t("servers.inventory.virtualization"), value: dash([h.virtualization, h.container, h.cloud].filter(Boolean).join(" · ")) },
          { name: t("servers.inventory.boot"), value: h.boot_time ? new Date(h.boot_time).toLocaleString() : "-" },
          { name: t("servers.inventory.timezone"), value: dash([h.timezone, h.locale].filter(Boolean).join(" · ")) },
        ]}
      />
      <Sub>{t("servers.inventory.firmware")}</Sub>
      {Object.keys(dmi).length === 0 ? (
        <EmptyState>{t("servers.inventory.empty")}</EmptyState>
      ) : (
        <FactList mono items={Object.keys(dmi).sort().map((k) => ({ key: k, name: k, value: dmi[k] }))} />
      )}
      <Sub>{t("servers.inventory.blockDevices")}</Sub>
      <Table
        head={[t("servers.inventory.col.name"), t("servers.inventory.col.model"), t("servers.inventory.col.size"), t("servers.inventory.col.filesystem"), t("servers.inventory.col.mount")]}
        rows={(h.block_devices ?? []).map((b) => [
          <span className="mono">{b.type === "part" ? `└ ${b.name}` : b.name}</span>,
          b.model,
          num(b.size_bytes) ? formatBytes(num(b.size_bytes)) : "",
          b.filesystem,
          <span className="mono">{b.mountpoint}</span>,
        ])}
      />
      <Sub>{t("servers.inventory.pci")}</Sub>
      <Table head={devHead} rows={deviceRows(h.pci)} />
      <Sub>{t("servers.inventory.usb")}</Sub>
      <Table head={devHead} rows={deviceRows(h.usb)} />
      <Sub>{t("servers.inventory.moreStats")}</Sub>
      <p>{t("servers.inventory.moreStatsText")}</p>
    </>
  );
}

function DriversView({ snap }: { snap: InventorySnapshot }) {
  const t = useT();
  const d = snap.drivers ?? {};
  const devices = d.devices ?? [];
  const none = devices.filter((x) => !x.driver);
  return (
    <>
      <Sub>{t("servers.inventory.devicesDrivers")}</Sub>
      <Table
        head={[t("servers.inventory.col.bus"), t("servers.inventory.col.slot"), t("servers.inventory.col.device"), t("servers.inventory.col.driver"), t("servers.inventory.col.version"), t("servers.inventory.col.firmware")]}
        rows={devices.map((x) => [
          x.bus,
          <span className="mono">{x.slot}</span>,
          x.description,
          x.driver ? x.driver : <StatusBadge state="warn">{t("servers.inventory.noDriver")}</StatusBadge>,
          x.driver_version,
          x.firmware,
        ])}
      />
      <p>{t("servers.inventory.withoutDriver", { count: none.length })}</p>
      <Sub>{t("servers.inventory.modules", { count: (d.modules ?? []).length })}</Sub>
      <Table
        head={[t("servers.inventory.col.name"), t("servers.inventory.col.size"), t("servers.inventory.col.usedBy"), t("servers.inventory.col.version")]}
        rows={(d.modules ?? []).map((m) => [<span className="mono">{m.name}</span>, formatBytes(num(m.size_bytes)), m.used_by ?? 0, m.version])}
      />
    </>
  );
}

function UsersView({ snap }: { snap: InventorySnapshot }) {
  const t = useT();
  const u = snap.users ?? {};
  const [system, setSystem] = useState(false);
  const users = (u.users ?? []).filter((x) => system || !x.system);
  return (
    <>
      <Notice kind="info">{t("servers.inventory.sudoNeedsGrant")}</Notice>
      <Sub>{t("servers.inventory.privileged")}</Sub>
      <Table
        head={[t("servers.inventory.col.group"), t("servers.inventory.col.members")]}
        rows={(u.groups ?? []).filter((g) => g.privilege).map((g) => [<span className="mono">{g.name}</span>, (g.members ?? []).join(", ")])}
        empty={t("servers.inventory.noPrivileged")}
      />
      <div className="ws-section-head">
        <h4 className="ws-section-title">{t("servers.inventory.accounts")}</h4>
        <Button className="mini-seg-btn alone" aria-pressed={system} onClick={() => setSystem(!system)}>
          {t("servers.inventory.showSystem")}
        </Button>
      </div>
      <Table
        head={[t("servers.inventory.col.name"), t("servers.inventory.col.uid"), t("servers.inventory.col.home"), t("servers.inventory.col.shell"), t("servers.inventory.col.groups"), t("servers.inventory.col.locked"), t("servers.inventory.col.lastLogin")]}
        rows={users.map((x) => [
          <span className="mono">{x.name}</span>,
          x.uid ?? 0,
          <span className="mono">{x.home}</span>,
          <span className="mono">{x.shell}</span>,
          (x.groups ?? []).join(", "),
          x.locked === "unknown" || !x.locked ? t("servers.inventory.lockedUnknown") : x.locked,
          x.last_login ? `${new Date(x.last_login).toLocaleString()}${x.last_login_from ? ` · ${x.last_login_from}` : ""}` : "",
        ])}
      />
      <Sub>{t("servers.inventory.groups")}</Sub>
      <Table
        head={[t("servers.inventory.col.group"), t("servers.inventory.col.gid"), t("servers.inventory.col.members")]}
        rows={(u.groups ?? []).filter((g) => (g.members ?? []).length > 0).map((g) => [<span className="mono">{g.name}</span>, g.gid ?? 0, (g.members ?? []).join(", ")])}
      />
    </>
  );
}

function ConfigView({ snap }: { snap: InventorySnapshot }) {
  const t = useT();
  const c = snap.config ?? {};
  const [pkgFilter, setPkgFilter] = useState("");
  const failed = (c.services ?? []).filter((s) => s.active === "failed");
  const pkgs = (c.packages ?? []).filter((p) => !pkgFilter || (p.name ?? "").includes(pkgFilter));
  return (
    <>
      <FactList
        items={[
          { name: t("servers.inventory.packageManager"), value: dash(c.package_manager && t("servers.inventory.packagesValue", { manager: c.package_manager, count: c.packages_total ?? 0 })) },
          {
            name: t("servers.inventory.pending"),
            value: c.pending_reported ? t("servers.inventory.pendingValue", { count: c.pending_updates ?? 0, security: c.pending_security ?? 0 }) + (c.reboot_required ? ` · ${t("servers.inventory.reboot")}` : "") : t("servers.inventory.pendingUnknown"),
          },
          { name: t("servers.inventory.firewall"), value: c.firewall ? `${c.firewall.tool ?? "-"} · ${c.firewall.state ?? "-"} · ${t("servers.inventory.rulesNeedGrant")}` : "-" },
          { name: t("servers.inventory.failedServices"), value: failed.length ? failed.map((s) => s.name).join(", ") : t("servers.inventory.noneFailed") },
        ]}
      />
      <Sub>{t("servers.inventory.services")}</Sub>
      <Table
        head={[t("servers.inventory.col.name"), t("servers.inventory.col.state"), t("servers.inventory.col.enabled"), t("servers.inventory.col.description")]}
        rows={(c.services ?? []).map((s) => [
          <span className="mono">{s.name}</span>,
          <StatusBadge state={s.active === "active" ? "ok" : s.active === "failed" ? "failed" : "off"}>{[s.active, s.sub].filter(Boolean).join(" / ")}</StatusBadge>,
          s.enabled,
          s.description,
        ])}
      />
      <Sub>{t("servers.inventory.scheduled")}</Sub>
      <Table
        head={[t("servers.inventory.col.name"), t("servers.inventory.col.schedule"), t("servers.inventory.col.user"), t("servers.inventory.col.program")]}
        rows={[
          ...(c.timers ?? []).map((x) => [<span className="mono">{x.name}</span>, x.next ? t("servers.inventory.nextRun", { when: new Date(x.next).toLocaleString() }) : x.active, "", <span className="mono">{x.unit}</span>]),
          ...(c.cron ?? []).map((x) => [<span className="mono">{x.source}</span>, <span className="mono">{x.schedule}</span>, x.user, <span className="mono">{x.program}</span>]),
        ]}
      />
      <Sub>{t("servers.inventory.sshd")}</Sub>
      {c.sshd && Object.keys(c.sshd).length > 0 ? (
        <FactList mono items={Object.keys(c.sshd).sort().map((k) => ({ key: k, name: k, value: c.sshd![k] }))} />
      ) : (
        <EmptyState>{t("servers.inventory.empty")}</EmptyState>
      )}
      <Sub>{t("servers.inventory.mounts")}</Sub>
      <Table
        head={[t("servers.inventory.col.mount"), t("servers.inventory.col.device"), t("servers.inventory.col.filesystem"), t("servers.inventory.col.options")]}
        rows={(c.mounts ?? []).map((m) => [<span className="mono">{m.mountpoint}</span>, <span className="mono">{m.device}</span>, m.fstype, <span className="mono">{m.options}</span>])}
      />
      <Sub>{t("servers.inventory.sysctl")}</Sub>
      {c.sysctl && Object.keys(c.sysctl).length > 0 ? (
        <FactList mono items={Object.keys(c.sysctl).sort().map((k) => ({ key: k, name: k, value: c.sysctl![k] }))} />
      ) : (
        <EmptyState>{t("servers.inventory.empty")}</EmptyState>
      )}
      <div className="ws-section-head">
        <h4 className="ws-section-title">{t("servers.inventory.packages", { count: c.packages_total ?? 0 })}</h4>
        <input type="search" aria-label={t("servers.inventory.filter")} placeholder={t("servers.inventory.filter")} value={pkgFilter} onChange={(e) => setPkgFilter(e.target.value)} />
      </div>
      <Table head={[t("servers.inventory.col.name"), t("servers.inventory.col.version"), t("servers.inventory.col.arch")]} rows={pkgs.map((p) => [<span className="mono">{p.name}</span>, <span className="mono">{p.version}</span>, p.arch])} />
    </>
  );
}

