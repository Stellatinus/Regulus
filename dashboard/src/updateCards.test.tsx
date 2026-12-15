import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { AptServer, RolloutStatus, UpdateStatus } from "./api";
import { LanguageProvider } from "./i18n";
import { AptCard } from "./updates/AptCard";
import { MeshCard } from "./updates/MeshCard";
import type { ServerRow } from "./updates/rows";

// The apt and Regulus Mesh cards of one node (the node window draws them). These
// cases were the per-server stack of Settings, Mesh updates before #883 moved the
// group actions to the Nodes page.

const now = new Date().toISOString();
const row = (extra: Partial<ServerRow> = {}): ServerRow => ({ id: "agent-1", name: "web1", online: true, version: "0.5.0-alpha.1", isHub: false, updateOnly: false, reportedAt: now, ...extra });

const server = (extra: Partial<AptServer> = {}): AptServer => ({
  id: "agent-1",
  hostname: "agent-1",
  reporting: true,
  supported: true,
  refreshed_at: new Date(Date.now() - 600_000).toISOString(),
  upgradable: 3,
  security: 2,
  held: 1,
  reboot_required: false,
  fresh: true,
  packages: [
    { name: "libssl3", old_version: "3.0.2-1", new_version: "3.0.2-2", security: true },
    { name: "openssh-server", old_version: "1:8.9-1", new_version: "1:8.9-2", security: true },
    { name: "tzdata", old_version: "2024a", new_version: "2024b", security: false },
  ],
  ...extra,
});

const apt = (info: AptServer | undefined, r: ServerRow = row()) => (
  <AptCard row={r} info={info} run={null} busy={false} onRefresh={vi.fn()} onUpgrade={vi.fn()} />
);

describe("choosing packages in the apt card (#711)", () => {
  it("hands the ticked packages to the page, which opens the confirmation", async () => {
    const onSelected = vi.fn();
    render(<AptCard row={row()} info={server({ selectable: true })} run={null} busy={false} onRefresh={vi.fn()} onUpgrade={vi.fn()} onUpgradeSelected={onSelected} />);
    await userEvent.click(screen.getByRole("button", { name: "Choose packages" }));
    await userEvent.click(screen.getByRole("button", { name: "Select security (2)" }));
    await userEvent.click(screen.getByRole("checkbox", { name: /tzdata/ }));
    await userEvent.click(screen.getByRole("button", { name: "Upgrade selected (3)" }));
    expect(onSelected).toHaveBeenCalledWith(["libssl3", "openssh-server", "tzdata"]);
  });

  it("offers no choice where the page gives no handler (the group bar), and says an old agent is too old", () => {
    const { rerender } = render(apt(server({ selectable: true })));
    expect(screen.queryByRole("button", { name: "Choose packages" })).not.toBeInTheDocument();
    rerender(<AptCard row={row()} info={server()} run={null} busy={false} onRefresh={vi.fn()} onUpgrade={vi.fn()} onUpgradeSelected={vi.fn()} />);
    expect(screen.getByRole("button", { name: "Choose packages" })).toBeDisabled();
  });

  it("speaks Italian", async () => {
    window.localStorage.setItem("regulus.language", "it");
    render(<AptCard row={row()} info={server({ selectable: true })} run={null} busy={false} onRefresh={vi.fn()} onUpgrade={vi.fn()} onUpgradeSelected={vi.fn()} />);
    await userEvent.click(screen.getByRole("button", { name: "Scegli i pacchetti" }));
    expect(screen.getByRole("button", { name: "Seleziona sicurezza (2)" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Aggiorna i selezionati (0)" })).toBeDisabled();
    expect(screen.getByRole("searchbox", { name: "Cerca pacchetti" })).toBeInTheDocument();
    window.localStorage.clear();
  });
});

describe("the apt card", () => {
  it("shows the packages, the security ones, the held ones and the package tags", () => {
    render(apt(server()));
    expect(screen.getByText("System packages (apt)")).toBeInTheDocument();
    expect(screen.getByText("3 packages")).toBeInTheDocument();
    expect(screen.getByText("2 security")).toBeInTheDocument();
    expect(screen.getByText("1 held")).toBeInTheDocument();
    expect(screen.getByText(/Last check: .+ ago/)).toBeInTheDocument();
    // #914: nothing under the title when nothing is waiting.
    expect(screen.queryByText("No package is waiting to be upgraded.")).not.toBeInTheDocument();
    const tags = within(screen.getByRole("list", { name: "Upgradable packages of web1" }));
    expect(tags.getAllByRole("listitem").map((e) => e.textContent)).toEqual(["libssl3", "openssh-server", "tzdata"]);
    expect(tags.getByTitle("libssl3: security update, 3.0.2-1 to 3.0.2-2")).toBeInTheDocument();
  });

  it("says an agent that sends no packages does, and gives no buttons for them", () => {
    render(apt(server({ reporting: false, packages: [] })));
    expect(screen.getByText("Unknown")).toBeInTheDocument();
    expect(screen.getByText(/does not report its packages/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Refresh list" })).not.toBeInTheDocument();
  });

  it("says a machine without apt has nothing to manage", () => {
    render(apt(server({ supported: false, packages: [], upgradable: 0, security: 0, held: 0 })));
    expect(screen.getByText("No apt")).toBeInTheDocument();
    expect(screen.getByText(/nothing to manage here/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Refresh list" })).not.toBeInTheDocument();
  });

  it("offers a refresh and not an upgrade while the lists are old", async () => {
    const onRefresh = vi.fn();
    render(<AptCard row={row()} info={server({ fresh: false })} run={null} busy={false} onRefresh={onRefresh} onUpgrade={vi.fn()} />);
    expect(screen.getByText(/Refresh the list before applying/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Upgrade/ })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Refresh list" }));
    expect(onRefresh).toHaveBeenCalled();
  });

  it("says a restart is required and that Regulus does not do it", () => {
    render(apt(server({ reboot_required: true })));
    expect(screen.getByText("Restart required")).toBeInTheDocument();
    expect(screen.getByText(/Regulus does not restart servers/)).toBeInTheDocument();
  });

  it("is in Italian", () => {
    window.localStorage.setItem("regulus.language", "it");
    render(<LanguageProvider>{apt(server())}</LanguageProvider>);
    expect(screen.getByText("Pacchetti di sistema (apt)")).toBeInTheDocument();
    expect(screen.getByText("3 pacchetti")).toBeInTheDocument();
    expect(screen.getByText("2 di sicurezza")).toBeInTheDocument();
  });
});

const idleRollout: RolloutStatus = { target: "0.5.0-alpha.1", state: "idle", candidates: [], agents: [], started_at: null, finished_at: null };
const hubStatus = { current_version: "0.5.0-alpha.1", update_available: true, latest: { version: "0.6.0", tag: "v0.6.0", prerelease: false, channel: "stable", url: "https://github.com/x", notes: "", published_at: now } } as unknown as UpdateStatus;

describe("the Regulus Mesh card", () => {
  const mesh = (r: ServerRow, rollout: RolloutStatus | null, status: UpdateStatus = hubStatus, onUpdate = vi.fn()) => (
    <MeshCard row={r} status={status} rollout={rollout} busy={false} onUpdate={onUpdate} />
  );

  it("asks once, in the dialog, when the update lowers the level of the node (#693)", async () => {
    const behind: RolloutStatus = { ...idleRollout, target: "0.6.0-alpha.1", target_level: "alpha", lowers_level: 1, candidates: [{ id: "agent-1", hostname: "web1", from: "0.5.0", status: "pending", lowers_level: true }] };
    const onUpdate = vi.fn();
    render(mesh(row(), behind, hubStatus, onUpdate));
    expect(screen.getByText("0.5.0 → 0.6.0-alpha.1")).toBeInTheDocument();
    expect(screen.getByText(/a less stable level than the one it runs now/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Update Mesh" }));
    const dialog = within(screen.getByRole("alertdialog", { name: "Update web1 to 0.6.0-alpha.1" }));
    expect(dialog.getByRole("button", { name: "Confirm" })).toBeDisabled();
    await userEvent.click(dialog.getByRole("checkbox", { name: "Move web1 to alpha" }));
    await userEvent.click(dialog.getByRole("button", { name: "Confirm" }));
    expect(onUpdate).toHaveBeenCalledWith(true);
  });

  it("points the hub's card at the hub's own update", () => {
    render(mesh(row({ id: "local", name: "hub-server", isHub: true }), idleRollout));
    expect(screen.getByText("0.5.0-alpha.1 → 0.6.0")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Update Mesh" })).toBeEnabled();
  });

  // #695: what the server itself reported, never the target.
  describe("the state shown after a hub update (#695)", () => {
    const hubNew = { ...hubStatus, current_version: "0.6.0-alpha.1", update_available: false } as UpdateStatus;
    const target: RolloutStatus = { ...idleRollout, target: "0.6.0-alpha.1" };

    it("says a server on the old version is a mixed pair, with when it reported", () => {
      const behind: RolloutStatus = { ...target, candidates: [{ id: "agent-1", hostname: "web1", from: "0.5.0-alpha.1", status: "pending" }] };
      render(mesh(row({ version: "0.5.0-alpha.1" }), behind, hubNew));
      expect(screen.getByText("0.5.0-alpha.1 → 0.6.0-alpha.1")).toBeInTheDocument();
      expect(screen.getByText(/Last check: .+ ago/)).toBeInTheDocument();
      expect(screen.getByText(/run different releases/)).toBeInTheDocument();
      expect(screen.queryByText("updated")).not.toBeInTheDocument();
    });

    it("shows no warning when both run the new version", () => {
      render(mesh(row({ version: "0.6.0-alpha.1" }), target, hubNew));
      // #914: only the last check, not a sentence that repeats the version.
      expect(screen.getByText(/^Last check: .+ ago\.$/)).toBeInTheDocument();
      expect(screen.queryByText(/Runs the same release as the hub/)).not.toBeInTheDocument();
      expect(screen.queryByText(/run different releases/)).not.toBeInTheDocument();
    });

    it("shows a server that has not reported as unknown, never as current", () => {
      render(mesh(row({ version: "", reportedAt: null }), target, hubNew));
      expect(screen.getByText("Has not reported its version yet.")).toBeInTheDocument();
      expect(screen.queryByText(/Runs the same release as the hub/)).not.toBeInTheDocument();
    });

    const done = (from: string): RolloutStatus => ({ ...target, state: "done", started_at: now, finished_at: now, agents: [{ id: "agent-1", hostname: "web1", from, status: "updated" }] });

    it("does not show the 'updated' of an older rollout against a server on another version", () => {
      render(mesh(row({ version: "0.5.0-alpha.1" }), done("0.4.0-alpha.1"), hubNew));
      expect(screen.getByText(/Runs 0\.5\.0-alpha\.1 while the hub runs 0\.6\.0-alpha\.1/)).toBeInTheDocument();
      expect(screen.queryByRole("status", { name: "Progress of the Regulus update of this server" })).not.toBeInTheDocument();
    });

    it("shows 'updated' when the server reports the version of the hub", () => {
      render(mesh(row({ version: "0.6.0-alpha.1" }), done("0.5.0-alpha.1"), hubNew));
      expect(screen.getByRole("status", { name: "Progress of the Regulus update of this server" })).toHaveTextContent("updated");
    });

    it("hides the 100% progress bar once the rollout finished more than 30 seconds ago (#958)", () => {
      const stale = new Date(Date.now() - 60 * 1000).toISOString();
      const oldDone: RolloutStatus = { ...done("0.5.0-alpha.1"), started_at: stale, finished_at: stale };
      render(mesh(row({ version: "0.6.0-alpha.1" }), oldDone, hubNew));
      expect(screen.queryByRole("status", { name: "Progress of the Regulus update of this server" })).not.toBeInTheDocument();
    });
  });
});

