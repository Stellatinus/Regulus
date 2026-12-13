import { render, screen, waitFor } from "@testing-library/react";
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
});
