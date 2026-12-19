import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import { DisksPage } from "./DisksPage";

const admin = {
  username: "admin",
  role: "admin",
  permissions: ["inventory.read", "inventory.manage"],
  created_at: "2025-01-01T00:00:00Z",
  disabled: false,
  two_factor: false,
};

describe("DisksPage", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("renders disk list and estimate reports", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => ({
        disks: [
          {
            key: "wwn:1234",
            kind: "wwn",
            identifiable: true,
            conflict: false,
            contested: false,
            agent: "web1",
            device: "sda",
            vendor: "ATA",
            model: "ST4000VN008",
            serial: "S1",
            wwn: "1234",
            transport: "sata",
            size_bytes: 4000000000000,
            virtual: false,
            present: true,
            first_seen: "2025-01-01T00:00:00Z",
            last_seen: "2025-06-01T00:00:00Z",
            status: "active",
            age_days: 151,
            power_on_hours: 3600,
            price_cents: 12000,
            currency: "EUR",
          },
        ],
        reports: {
          total_disks: 1,
          active_disks: 1,
          not_seen_disks: 0,
          retired_disks: 0,
          failed_disks: 0,
          avg_lifetime_days: 0,
          replacement_rate_per_year: 0,
          projected_replacements_next_year: 0,
          total_spent_cents: 12000,
          priced_disks: 1,
          avg_price_cents: 12000,
          projected_cost_next_year_cents: 0,
          currency: "EUR",
          is_estimate: true,
        },
      }),
    } as Response);

    render(<DisksPage user={admin} />);

    await waitFor(() => expect(screen.getByText("ATA ST4000VN008")).toBeInTheDocument());
    expect(screen.getByText("web1")).toBeInTheDocument();
    expect(screen.getByText("151 d · 3600 h")).toBeInTheDocument();
    expect(screen.getAllByText("120.00 EUR").length).toBeGreaterThanOrEqual(1);
  });

  it("renders service I/O ranking, cgroup notice, and directory space", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const url = typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      if (url.includes("/api/disks/usage/ranking")) {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            period: "24h0m0s",
            from: "2025-05-31T00:00:00Z",
            to: "2025-06-01T00:00:00Z",
            agents: [
              { agent: "web1", cgroup_io_state: "ok" },
              { agent: "db2", cgroup_io_state: "not_enabled" },
            ],
            ranking: [
              { agent: "web1", unit: "nginx.service", disk_key: "wwn:1234", device: "sda", read_bytes: 1024, write_bytes: 8192 },
            ],
            services_space: [
              {
                agent: "web1",
                unit: "nginx.service",
                path: "/var/log/nginx",
                kind: "logs",
                mount_point: "/var/log",
                fs_type: "ext4",
                device: "sda",
                bytes: 4096,
                status: "ok",
                collected_at: "2025-06-01T00:00:00Z",
              },
            ],
          }),
        } as Response;
      }
      return {
        ok: true,
        status: 200,
        json: async () => ({
          disks: [],
          reports: {
            total_disks: 0,
            active_disks: 0,
            not_seen_disks: 0,
            retired_disks: 0,
            failed_disks: 0,
            avg_lifetime_days: 0,
            replacement_rate_per_year: 0,
            projected_replacements_next_year: 0,
            total_spent_cents: 0,
            priced_disks: 0,
            avg_price_cents: 0,
            projected_cost_next_year_cents: 0,
            currency: "EUR",
            is_estimate: true,
          },
        }),
      } as Response;
    });

    render(<DisksPage user={admin} />);

    await waitFor(() => expect(screen.getByText("Usage by service")).toBeInTheDocument());
    expect(screen.getAllByText("nginx.service").length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText("/var/log/nginx")).toBeInTheDocument();
    expect(screen.getByText(/Cgroup v2 I\/O accounting is not enabled on: db2/)).toBeInTheDocument();
  });

  it("shows forgotten server instead of raw forgotten-<hex> id in disks list and move history", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const url = typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      if (url.includes("/events")) {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            key: "wwn:9999",
            events: [
              {
                id: 1,
                at: "2025-06-02T00:00:00Z",
                identity_key: "wwn:9999",
                event: "moved",
                agent_id: "web2",
                from_agent: "forgotten-a1b2c3d4e5f6",
                to_agent: "web2",
              },
              {
                id: 2,
                at: "2025-06-01T00:00:00Z",
                identity_key: "wwn:9999",
                event: "not_seen",
                agent_id: "forgotten-a1b2c3d4e5f6",
              },
            ],
          }),
        } as Response;
      }
      if (url.includes("/api/disks/io")) {
        return {
          ok: true,
          status: 200,
          json: async () => ({ source: "kernel", points: [] }),
        } as Response;
      }
      return {
        ok: true,
        status: 200,
        json: async () => ({
          disks: [
            {
              key: "wwn:9999",
              kind: "wwn",
              identifiable: true,
              conflict: false,
              contested: false,
              agent: "forgotten-a1b2c3d4e5f6",
              device: "sdb",
              vendor: "ATA",
              model: "ST8000VN004",
              serial: "S9",
              wwn: "9999",
              transport: "sata",
              size_bytes: 8000000000000,
              virtual: false,
              present: false,
              first_seen: "2025-01-01T00:00:00Z",
              last_seen: "2025-06-01T00:00:00Z",
              status: "not_seen",
              age_days: 151,
            },
          ],
          reports: {
            total_disks: 1,
            active_disks: 0,
            not_seen_disks: 1,
            retired_disks: 0,
            failed_disks: 0,
            avg_lifetime_days: 0,
            replacement_rate_per_year: 0,
            projected_replacements_next_year: 0,
            total_spent_cents: 0,
            priced_disks: 0,
            avg_price_cents: 0,
            projected_cost_next_year_cents: 0,
            currency: "EUR",
            is_estimate: true,
          },
        }),
      } as Response;
    });

    render(<DisksPage user={admin} />);

    await waitFor(() => expect(screen.getByText("ATA ST8000VN004")).toBeInTheDocument());
    expect(screen.getByText("forgotten server")).toBeInTheDocument();
    expect(screen.queryByText("forgotten-a1b2c3d4e5f6")).not.toBeInTheDocument();

    fireEvent.click(screen.getByText("ATA ST8000VN004"));
    await waitFor(() => expect(screen.getByText(/\(forgotten server → web2\)/)).toBeInTheDocument());
    expect(screen.getByText(/\(forgotten server\)/)).toBeInTheDocument();
    expect(screen.queryByText(/forgotten-a1b2c3d4e5f6/)).not.toBeInTheDocument();
  });
});
