// A fake hub for the single-file demo: it replaces fetch and WebSocket in the
// page so the real dashboard runs with no server. Everything here is invented
// data. It is used only by the demo build (demo.html), never by the hub's UI.

type Json = unknown;
const now = () => Date.now();
const iso = (ms: number) => new Date(ms).toISOString();
const GB = 1024 ** 3;

// ---- invented nodes ------------------------------------------------------

interface DemoNode {
  id: string;
  name: string;
  role: "hub" | "agent";
  hostname: string;
  os: string;
  os_version: string;
  kernel: string;
  arch: string;
  cpus: number;
  mem: number;
  disks: { mount: string; fs: string; total: number; used: number }[];
  base: { cpu: number; mem: number };
  status: "connected" | "stale";
  container?: string;
}

const NODES: DemoNode[] = [
  { id: "local", name: "regulus-hub", role: "hub", hostname: "regulus", os: "Debian GNU/Linux", os_version: "13", kernel: "6.12.9-amd64", arch: "amd64", cpus: 4, mem: 8 * GB, disks: [{ mount: "/", fs: "ext4", total: 120 * GB, used: 38 * GB }], base: { cpu: 22, mem: 0.42 }, status: "connected" },
  { id: "node-web-01", name: "web-01", role: "agent", hostname: "web-01", os: "Ubuntu", os_version: "24.04", kernel: "6.8.0-48-generic", arch: "amd64", cpus: 8, mem: 16 * GB, disks: [{ mount: "/", fs: "ext4", total: 200 * GB, used: 91 * GB }, { mount: "/var/www", fs: "xfs", total: 500 * GB, used: 212 * GB }], base: { cpu: 46, mem: 0.63 }, status: "connected" },
  { id: "node-db-01", name: "db-01", role: "agent", hostname: "db-01", os: "Debian GNU/Linux", os_version: "12", kernel: "6.1.0-27-amd64", arch: "amd64", cpus: 16, mem: 64 * GB, disks: [{ mount: "/", fs: "ext4", total: 100 * GB, used: 22 * GB }, { mount: "/var/lib/postgresql", fs: "ext4", total: 2000 * GB, used: 1410 * GB }], base: { cpu: 31, mem: 0.78 }, status: "connected" },
  { id: "node-nas-01", name: "nas-01", role: "agent", hostname: "nas-01", os: "Debian GNU/Linux", os_version: "12", kernel: "6.1.0-27-arm64", arch: "arm64", cpus: 4, mem: 8 * GB, disks: [{ mount: "/", fs: "ext4", total: 32 * GB, used: 9 * GB }, { mount: "/mnt/pool", fs: "btrfs", total: 8000 * GB, used: 5200 * GB }], base: { cpu: 9, mem: 0.35 }, status: "connected" },
  { id: "node-ci-01", name: "ci-runner", role: "agent", hostname: "ci-runner", os: "Ubuntu", os_version: "22.04", kernel: "5.15.0-122-generic", arch: "amd64", cpus: 8, mem: 32 * GB, disks: [{ mount: "/", fs: "ext4", total: 300 * GB, used: 262 * GB }], base: { cpu: 71, mem: 0.55 }, status: "stale", container: "lxc" },
];

const BOOT = now() - 11 * 86400_000;
const rnd = (seed: number) => {
  const x = Math.sin(seed * 12.9898) * 43758.5453;
  return x - Math.floor(x);
};

function point(n: DemoNode, t: number, k: number) {
  const idx = NODES.indexOf(n);
  const wave = Math.sin(t / 60000 + idx) * 12 + Math.sin(t / 9000 + idx * 3) * 6;
  const cpu = Math.max(1, Math.min(99, n.base.cpu + wave + (rnd(k + idx) - 0.5) * 8));
  const memUsed = Math.min(0.97, n.base.mem + Math.sin(t / 300000 + idx) * 0.04) * n.mem;
  const up = (t - BOOT) / 1000;
  const swapTotal = 2 * GB;
  return {
    at: iso(t),
    cpu_percent: Math.round(cpu * 10) / 10,
    load_1: Math.round(((cpu / 100) * n.cpus + 0.1) * 100) / 100,
    load_5: Math.round(((n.base.cpu / 100) * n.cpus + 0.15) * 100) / 100,
    load_15: Math.round(((n.base.cpu / 100) * n.cpus + 0.2) * 100) / 100,
    memory_total_bytes: n.mem,
    memory_used_bytes: Math.round(memUsed),
    gpus_reported: true,
    memory_available_bytes: Math.round(n.mem - memUsed),
    swap_total_bytes: swapTotal,
    swap_used_bytes: Math.round(swapTotal * 0.05),
    uptime_seconds: Math.round(up),
    disks: n.disks.map((d) => ({ mount_point: d.mount, filesystem: d.fs, total_bytes: d.total, used_bytes: d.used })),
    networks: [
      {
        interface: "eth0",
        rx_bytes: Math.round(up * 120_000),
        tx_bytes: Math.round(up * 60_000),
        rx_bytes_per_sec: Math.round(80_000 + Math.abs(wave) * 20_000 + rnd(k) * 30_000),
        tx_bytes_per_sec: Math.round(40_000 + Math.abs(wave) * 9_000 + rnd(k + 7) * 15_000),
      },
    ],
  };
}

// The inventory of a node (#62), as the hub serves it: a plausible machine
// with one part partial, so the demo shows the notes too. An offline node
// shows the last one kept.
function inventoryOf(n: DemoNode) {
  const connected = n.status === "connected";
  const at = iso(now() - 3600_000);
  return {
    agent: n.id,
    connected,
    state: connected ? "reported" : "offline",
    can_refresh: connected,
    inventory_version: 1,
    trigger: "change",
    collected_at: at,
    received_at: at,
    security_facts: connected ? { unattended_upgrades: true } : undefined,
    snapshot: {
      inventory_version: 1,
      collected_at: at,
      duration_ms: 140,
      trigger: "change",
      sections: [
        { name: "network", state: "ok" },
        { name: "hardware", state: "partial", notes: [{ code: "permission_denied", subject: "/sys/class/dmi/id/product_serial" }] },
        { name: "drivers", state: "ok" },
        { name: "users", state: "ok", notes: [{ code: "needs_grant", subject: "sudo rules" }] },
        { name: "config", state: "ok" },
      ],
      network: {
        hostname: n.hostname,
        fqdn: `${n.hostname}.lan`,
        dns_servers: ["192.168.1.1"],
        dns_search: ["lan"],
        interfaces: [
          { name: "lo", kind: "loopback", state: "unknown", mtu: 65536, addresses: ["127.0.0.1/8", "::1/128"] },
          { name: "eth0", kind: "ether", state: "up", mtu: 1500, mac: "52:54:00:12:34:56", speed_mbps: 1000, driver: "virtio_net", addresses: ["192.168.1.20/24"] },
        ],
        routes: [{ destination: "0.0.0.0/0", gateway: "192.168.1.1", interface: "eth0", metric: 100 }],
        listeners: [
          { protocol: "tcp", address: "0.0.0.0", port: 22, process: "sshd", pid: 812, user: "root" },
          { protocol: "tcp", address: "0.0.0.0", port: 8443 },
        ],
      },
      hardware: {
        cpu_model: "Demo CPU @ 3.0GHz",
        cpu_sockets: 1,
        cpu_cores: n.cpus,
        cpu_threads: n.cpus,
        memory_bytes: String(n.mem),
        os_name: `${n.os} ${n.os_version}`,
        kernel: n.kernel,
        arch: n.arch,
        virtualization: "kvm",
        boot_time: iso(BOOT),
        timezone: "Europe/Rome",
        locale: "en_US.UTF-8",
        dmi: { sys_vendor: "QEMU", product_name: "Standard PC (Q35 + ICH9, 2009)", bios_version: "1.16.2" },
        block_devices: n.disks.map((d, i) => ({ name: `sd${"abc"[i]}`, type: "disk", model: `Demo disk ${i + 1}`, size_bytes: String(d.total), filesystem: d.fs, mountpoint: d.mount })),
        pci: [
          { slot: "0000:00:01.0", class_name: "display", vendor_id: "1234", device_id: "1111", driver: "bochs-drm" },
          { slot: "0000:00:02.0", class_name: "network", vendor_id: "1af4", device_id: "1000", driver: "virtio-pci" },
        ],
        usb: [],
      },
      drivers: {
        devices: [
          { bus: "pci", slot: "0000:00:02.0", description: "network 1af4:1000", driver: "virtio-pci" },
          { bus: "pci", slot: "0000:00:03.0", description: "other 1b36:0001" },
        ],
        modules: [{ name: "virtio_net", size_bytes: "73728", used_by: 0 }],
      },
      users: {
        sudo_rules_state: "needs_grant",
        users: [
          { name: "root", uid: 0, gid: 0, home: "/root", shell: "/bin/bash", system: false, groups: ["root"], locked: "unknown" },
          { name: "admin", uid: 1000, gid: 1000, home: "/home/admin", shell: "/bin/bash", groups: ["admin", "sudo"], locked: "unknown", last_login: iso(now() - 86400_000), last_login_from: "192.168.1.5" },
          { name: "regulus", uid: 998, gid: 998, home: "/var/lib/regulus", shell: "/usr/sbin/nologin", system: true, locked: "unknown" },
        ],
        groups: [
          { name: "sudo", gid: 27, members: ["admin"], privilege: "sudo" },
          { name: "admin", gid: 1000, members: ["admin"] },
        ],
      },
      config: {
        package_manager: "dpkg",
        packages_total: 3,
        packages: [
          { name: "openssh-server", version: "1:9.6p1-3ubuntu13", arch: "amd64" },
          { name: "regulus", version: "1.0.0", arch: "amd64" },
          { name: "systemd", version: "255.4-1ubuntu8", arch: "amd64" },
        ],
        pending_reported: true,
        pending_updates: 4,
        pending_security: 1,
        services: [
          { name: "ssh.service", description: "OpenBSD Secure Shell server", active: "active", sub: "running", enabled: "enabled" },
          { name: "regulus.service", description: "Regulus", active: "active", sub: "running", enabled: "enabled" },
        ],
        timers: [{ name: "apt-daily.timer", unit: "apt-daily.service", active: "active", next: iso(now() + 6 * 3600_000) }],
        cron: [{ source: "/etc/crontab", user: "root", schedule: "17 * * * *", program: "run-parts" }],
        firewall: { tool: "ufw", state: "active" },
        sshd: { permitrootlogin: "no", passwordauthentication: "no", port: "22" },
        mounts: n.disks.map((d, i) => ({ device: `/dev/sd${"abc"[i]}1`, mountpoint: d.mount, fstype: d.fs, options: "rw,relatime" })),
        sysctl: { "net.ipv4.ip_forward": "0" },
      },
    },
  };
}

function seriesOf(n: DemoNode, count: number, stepMs = 1000) {
  const end = now();
  const out = [];
  for (let i = count - 1; i >= 0; i--) out.push(point(n, end - i * stepMs, end - i));
  return out;
}

function agentOf(n: DemoNode) {
  const connected = n.status === "connected";
  return {
    id: n.id,
    name: n.name,
    role: n.role,
    version: "1.0.0",
    status: n.status,
    compatibility: "current",
    protocol_version: 1,
    hostname: n.hostname,
    os: n.os,
    os_version: n.os_version,
    kernel: n.kernel,
    arch: n.arch,
    cpu_count: n.cpus,
    memory_total_bytes: n.mem,
    connected_at: iso(BOOT + 3600_000),
    last_seen_at: iso(now()),
    last_heartbeat: iso(now() - (connected ? 2000 : 90_000)),
    metrics_at: iso(now() - (connected ? 1000 : 90_000)),
    uptime_seconds: Math.round((now() - BOOT) / 1000),
    cert_not_after: iso(now() + 200 * 86400_000),
    container: n.container,
    collector: "linux",
  };
}

// ---- users ----------------------------------------------------------------

const PERMISSIONS = [
  ["servers.view", "See the servers and their metrics"],
  ["servers.manage", "Enroll, rename and revoke servers"],
  ["terminal.use", "Open a terminal on a server"],
  ["users.manage", "Manage users"],
  ["roles.manage", "Manage roles"],
  ["tokens.manage", "Manage everybody's API tokens"],
  ["tokens.create", "Create own API tokens"],
  ["updates.apply", "Install updates"],
  ["inventory.read", "Read the inventory"],
  ["inventory.system", "See the full inventory of a server"],
  ["settings.manage", "Change the settings"],
].map(([id, description]) => ({ id, description }));

// Every permission the dashboard checks, so the demo shows every page.
const ALL = [
  ...new Set([
    ...PERMISSIONS.map((p) => p.id),
    "alerts.manage", "apps.manage", "audit.read", "backup.create", "core.update", "disks.read", "inventory.read",
    "plugins.manage", "servers.forget", "servers.power", "servers.read", "settings.view", "store.update", "nodes.view",
  ]),
];
const ME = {
  username: "admin",
  role: "admin",
  permissions: ALL,
  created_at: iso(BOOT),
  disabled: false,
  two_factor: true,
};
const USERS = [
  ME,
  { username: "giulia", role: "operator", created_at: iso(BOOT + 86400_000), disabled: false, two_factor: true, first_name: "Giulia", last_name: "Conti", email: "giulia@example.org", has_picture: false },
  { username: "marco", role: "viewer", created_at: iso(BOOT + 3 * 86400_000), disabled: false, two_factor: false },
  { username: "old-intern", role: "viewer", created_at: iso(BOOT + 4 * 86400_000), disabled: true, two_factor: false },
];

const AUDIT = [
  ["auth.login", "admin", "", "Signed in"],
  ["agent.enroll", "admin", "web-01", "Server enrolled"],
  ["user.create", "admin", "marco", "User created"],
  ["terminal.open", "giulia", "db-01", "Terminal opened"],
  ["settings.update", "admin", "", "Security settings changed"],
  ["auth.login", "giulia", "", "Signed in"],
].map(([event, actor, target, detail], i) => ({ id: 100 - i, at: iso(now() - i * 3_600_000), actor, event, target, remote: "10.0.0.7", detail }));

// ---- routing --------------------------------------------------------------

let layout: Json = null;
const store = new Map<string, Json>();

const empty204 = () => new Response(null, { status: 204 });
const json = (body: Json, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

function route(method: string, url: URL, body: unknown): Response {
  const p = url.pathname;
  const q = url.searchParams;
  let m: RegExpMatchArray | null;

  if (p === "/api/auth/me") return json({ setup_required: false, user: ME });
  if (p === "/api/auth/login" || p === "/api/auth/logout") return method === "POST" && p.endsWith("login") ? json(ME) : empty204();
  if (p === "/api/database") return json({ ok: true });
  if (p === "/api/database/check")
    return json({
      engine: "sqlite",
      ok: true,
      checked_at: iso(now()),
      checks: [
        { id: "engine", status: "ok", value: "SQLite" },
        { id: "reachable", status: "ok" },
        { id: "version", status: "ok", value: "3.46.0" },
        { id: "privileges", status: "not_applicable" },
        { id: "migrations", status: "ok", value: "20", args: { applied: "20", known: "20" } },
        { id: "tls", status: "not_applicable" },
      ],
    });
  if (p === "/api/layout") {
    if (method === "PUT") {
      layout = (body as { layout: Json }).layout;
      return empty204();
    }
    return json({ layout, updated_at: layout ? iso(now()) : null });
  }
  if (p === "/api/agents") {
    const all = q.get("all") === "true";
    return json(NODES.map(agentOf).filter((a) => all || a.status === "connected" || a.status === "stale"));
  }
  if ((m = p.match(/^\/api\/agents\/([^/]+)\/metrics$/))) {
    const n = NODES.find((x) => x.id === decodeURIComponent(m![1]));
    if (!n) return json({ error: "not found" }, 404);
    if (q.get("from") && q.get("to")) {
      const from = Date.parse(q.get("from")!), to = Date.parse(q.get("to")!);
      const step = Math.max(1, parseInt(q.get("step") ?? "60", 10)) * 1000;
      const points = [];
      for (let t = from, k = 0; t <= to && k < 1000; t += step, k++) points.push(point(n, t, k));
      return json({ agent: n.id, points, source: "demo", step_seconds: step / 1000, retention_seconds: 30 * 86400 });
    }
    return json({ agent: n.id, points: seriesOf(n, Math.min(Number(q.get("limit")) || 600, 600)) });
  }
  if ((m = p.match(/^\/api\/agents\/([^/]+)\/inventory(\/refresh)?$/))) {
    const n = NODES.find((x) => x.id === decodeURIComponent(m![1]));
    if (!n) return json({ error: "not found", code: "inventory_unavailable" }, 404);
    if (m[2] && n.status !== "connected") return json({ error: "The server is offline.", code: "inventory_offline" }, 409);
    const inv = inventoryOf(n);
    if (m[2]) {
      const at = iso(now());
      return json({ ...inv, trigger: "request", collected_at: at, received_at: at, snapshot: { ...inv.snapshot, collected_at: at, trigger: "request" } });
    }
    return json(inv);
  }
  if ((m = p.match(/^\/api\/agents\/([^/]+)\/disks$/))) {
    const id = decodeURIComponent(m[1]);
    const n = NODES.find((x) => x.id === id);
    return json({
      agent: id,
      disks: (n?.disks ?? []).map((d, i) => ({
        key: `${id}-disk${i}`, kind: i === 0 ? "ssd" : "hdd", identifiable: true, conflict: false, contested: false,
        agent: id, device: `/dev/sd${"abc"[i]}`, vendor: "Samsung", model: `Demo disk ${i + 1}`, serial: `DEMO${i}00${i}`,
        size_bytes: d.total, last_seen: iso(now()),
      })),
    });
  }
  // Disk health (#149): the first disk of each server is read, a demo history
  // of 60 daily samples with slowly growing wear and written data.
  if ((m = p.match(/^\/api\/agents\/([^/]+)\/smart$/))) {
    const id = decodeURIComponent(m[1]);
    const n = NODES.find((x) => x.id === id);
    return json({
      agent: id, state: "ok", smart_version: 1, reported_at: iso(now()),
      disks: (n?.disks ?? []).map((d, i) => ({
        key: `${id}-disk${i}`, device: `/dev/sd${"abc"[i]}`, vendor: "Samsung", model: `Demo disk ${i + 1}`, transport: "sata",
        size_bytes: d.total, status: "ok", protocol: "ATA", verdict: "passed", block_size: 512, read_at: iso(now()), current: true,
        values: [
          { metric: "power_on_hours", source: "ata:9", raw: 21000 + i * 1000 },
          { metric: "temperature_celsius", source: "smartctl:temperature.current", raw: 34 + i },
          { metric: "reallocated_sectors", source: "ata:5", raw: 0, normalized: 100 },
        ],
      })),
    });
  }
  if (p === "/api/disks/smart/history") {
    const key = q.get("key") ?? "";
    const points = [];
    for (let k = 59; k >= 0; k--) {
      const used = 60 - k;
      points.push({
        at: iso(now() - k * 86_400_000), verdict: "passed", block_size: 512,
        values: { temperature_celsius: 33 + (k % 5), lbas_written: 9e10 + used * 4e8, reallocated_sectors: 0 },
        normalized: { wear_leveling: 98 - Math.floor(used / 30) },
      });
    }
    return json({
      key, agent: key.split("-disk")[0], device: "/dev/sda", from: points[0].at, to: points[points.length - 1].at, points,
      sources: { temperature_celsius: "smartctl:temperature.current", lbas_written: "ata:241", reallocated_sectors: "ata:5", wear_leveling: "ata:177" },
      total: points.length, thinned: false, interval_seconds: 3600, retention_days: 3650,
    });
  }
  if ((m = p.match(/^\/api\/agents\/([^/]+)$/))) {
    const n = NODES.find((x) => x.id === decodeURIComponent(m![1]));
    return n ? json(agentOf(n)) : json({ error: "not found" }, 404);
  }
  if (p === "/api/users") return json(USERS.map((u) => (u.username === "admin" ? { ...u, first_name: "Giacomo", last_name: "Moretti", email: "giacomo@example.org", has_picture: false } : u)));
  if (p === "/api/account/profile") return json({ first_name: "Giacomo", last_name: "Moretti", email: "giacomo@example.org", has_picture: false });
  if (p === "/api/roles")
    return json({
      permissions: PERMISSIONS,
      roles: [
        { name: "admin", description: "Everything", builtin: true, permissions: ALL, users: 1 },
        { name: "operator", description: "Day-to-day work on servers", builtin: true, permissions: ["servers.view", "terminal.use", "tokens.create"], users: 1 },
        { name: "viewer", description: "Read only", builtin: true, permissions: ["servers.view"], users: 2 },
      ],
    });
  if (p === "/api/audit") return json(AUDIT);
  if (p === "/api/tokens")
    return json([{ id: 1, name: "grafana", prefix: "rgl_8f2a", permissions: ["servers.view"], created_at: iso(now() - 9 * 86400_000), expires_at: null, last_used_at: iso(now() - 600_000), last_used_ip: "10.0.0.20", revoked_at: null }]);
  if (p === "/api/account/sessions")
    return json([{ id: "s1", remote_addr: "10.0.0.7", user_agent: "Mozilla/5.0 (X11; Linux x86_64) Chrome/156.0", created_at: iso(now() - 3_600_000), last_used_at: iso(now()), expires_at: iso(now() + 86400_000), current: true }]);
  if (p === "/api/account/two-factor") return json({ enabled: true, recovery_codes_left: 8 });
  if (p === "/api/settings/security") return json({ require_two_factor: false, session_hours: 24 });
  if (p === "/api/settings/terminal-http") return json({ allowed: true });
  if (p === "/api/alerts/channels")
    return json([{ id: 1, name: "On-call phone", kind: "ntfy", enabled: true, language: "en", ntfy: { server: "https://ntfy.example.org", topic: "regulus-alerts", minimal: false } }]);
  if (p === "/api/enrollment-tokens") return json([]);
  if (p === "/api/agents/listener") return json({ address: "0.0.0.0:8443", enabled: true });
  if (p === "/api/certificates")
    return json({ ca: { not_after: iso(now() + 3000 * 86400_000), days_left: 3000 }, ends: [], agents_unknown: 0, warn_days: 30, warnings: [] });
  if (p === "/api/plugins") return json({ hub: { enabled: true, plugins: [
    { id: "disks", version: "0.4.1", state: "loaded", restarts: 0, since: new Date(Date.now() - 3 * 86400_000).toISOString() },
    { id: "example-hello", version: "0.1.0", state: "running", restarts: 0, since: new Date(Date.now() - 3600_000).toISOString() },
    { id: "uptime-monitor", version: "1.2.0", state: "failed", restarts: 5, last_error: "exit status 1", since: new Date(Date.now() - 600_000).toISOString() },
  ] } });
  if (p === "/api/plugins/ui") return json([]);
  if (p === "/api/store") return json({ sources: [], plugins: [], apps: [] });
  if (p === "/api/store/progress") return json({ active: [] });
  if (p === "/api/updates")
    return json({
      current_version: "1.0.0", release_build: true, checks_enabled: true, mode: "download", channel: "stable", platform: "linux/amd64",
      checked_at: iso(now() - 600_000), succeeded_at: iso(now() - 600_000), checking: false,
      latest: { version: "1.1.0", tag: "v1.1.0", prerelease: false, channel: "stable", url: "https://example.org/releases/v1.1.0", notes: "Demo release notes.", published_at: iso(now() - 2 * 86400_000) },
      update_available: true, staged: null, downloading: false, apply_enabled: true, apply_available: false, applying: false, last_apply: null,
    });
  if (p === "/api/updates/rollout")
    return json({ target: "1.0.0", state: "idle", candidates: [], agents: [], started_at: null, finished_at: null });
  if (p === "/api/updates/apt")
    return json({
      servers: NODES.filter((n) => n.status === "connected").map((n, i) => ({
        id: n.id, hostname: n.hostname, reporting: true, supported: true, refreshed_at: iso(now() - 1_800_000),
        upgradable: i * 3, security: i, held: 0, reboot_required: i === 2, fresh: true,
        packages: i ? [{ name: "openssl", old_version: "3.0.13-1", new_version: "3.0.15-1", security: true }, { name: "curl", old_version: "8.5.0-1", new_version: "8.5.0-2", security: false }] : [],
      })),
      run: null,
    });
  if (p === "/api/me/quick-commands") return json([{ id: 1, label: "Disk usage", command: "df -h" }, { id: 2, label: "Top", command: "top -bn1 | head" }]);
  if (p === "/api/apps")
    return json({
      helper: "ready",
      checked_at: iso(now()),
      runtime: { backend: "docker", installed: true, compose: true, running: true, checked: true, ready: true, missing: [], version: "27.3.1", compose_version: "2.29.7", install: { supported: true } },
      apps: [
        { id: "nextcloud", title: "Nextcloud", version: "30.0", installed_at: iso(now() - 5 * 86400_000), status: "running", ports: [] },
        { id: "uptime-kuma", title: "Uptime Kuma", version: "1.23", installed_at: iso(now() - 2 * 86400_000), status: "running", ports: [] },
      ],
    });
  if (p === "/api/backup") return json({ enabled: false });
  if ((m = p.match(/^\/api\/agents\/([^/]+)\/ssh$/))) return json({ state: "on", sshd: "running", username: "regulus" });
  if ((m = p.match(/^\/api\/agents\/([^/]+)\/power$/))) return json({ available: true, is_hub: m[1] === "local" });

  if (method !== "GET") return store.has(p) ? json(store.get(p)) : empty204();
  console.info("[demo] no fake data for", method, p);
  return json({ error: "Not available in the demo", code: "demo" }, 404);
}

const realFetch = window.fetch.bind(window);
window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
  const url = new URL(typeof input === "string" ? input : input instanceof URL ? input.href : input.url, window.location.href);
  if (!url.pathname.startsWith("/api/")) return realFetch(input, init);
  let body: unknown;
  try {
    body = init?.body ? JSON.parse(String(init.body)) : undefined;
  } catch {
    body = undefined;
  }
  await new Promise((r) => setTimeout(r, 40));
  return route((init?.method ?? "GET").toUpperCase(), url, body);
};

// ---- fake live stream ------------------------------------------------------

class FakeStream {
  onopen: (() => void) | null = null;
  onmessage: ((e: { data: unknown }) => void) | null = null;
  onclose: ((e?: { code?: number; reason?: string }) => void) | null = null;
  onerror: (() => void) | null = null;
  readyState = 0;
  private timer: ReturnType<typeof setInterval> | undefined;
  private k = 0;

  constructor(public url: string) {
    setTimeout(() => {
      this.readyState = 1;
      this.onopen?.();
      this.emit({ type: "snapshot", agents: NODES.map(agentOf), stale_after_seconds: 60 });
      this.timer = setInterval(() => this.tick(), 1000);
    }, 50);
  }

  private emit(msg: Json) {
    this.onmessage?.({ data: JSON.stringify(msg) });
  }

  private tick() {
    this.k++;
    for (const n of NODES) {
      if (n.status !== "connected") continue;
      this.emit({ type: "agent.metrics", id: n.id, agent_id: n.id, agent: n.id, point: point(n, now(), this.k), metrics: point(n, now(), this.k) });
    }
  }

  send() {}
  close() {
    clearInterval(this.timer);
    this.readyState = 3;
    this.onclose?.();
  }
}

// The terminal is not a real shell: it only echoes what is typed.
class FakeTerminal extends FakeStream {
  binaryType = "arraybuffer";
  constructor(url: string) {
    super(url);
  }
  override send() {}
}

const RealWebSocket = window.WebSocket;
function DemoWebSocket(this: unknown, url: string | URL, protocols?: string | string[]) {
  const u = String(url);
  if (u.includes("/api/stream")) return new FakeStream(u);
  if (u.includes("/terminal")) return new FakeTerminal(u);
  return new RealWebSocket(url, protocols);
}
(DemoWebSocket as unknown as { prototype: unknown }).prototype = RealWebSocket.prototype;
Object.assign(DemoWebSocket, { CONNECTING: 0, OPEN: 1, CLOSING: 2, CLOSED: 3 });
window.WebSocket = DemoWebSocket as unknown as typeof WebSocket;
