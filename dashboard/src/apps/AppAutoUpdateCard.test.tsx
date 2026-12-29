import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import { LanguageProvider } from "../i18n";
import { AppAutoUpdateCard } from "./AppAutoUpdateCard";
import * as api from "../api";

describe("AppAutoUpdateCard", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("warns before installing app-auto-update on first enable", async () => {
    vi.spyOn(api, "fetchAppsAutoUpdate").mockResolvedValue({
      available: true,
      apps: [],
      window: "03:00",
      automation_installed: false,
      automation_id: "app-auto-update",
      automation_version: "1.0.0",
      required_permission: "apps.update",
    });
    const saveSpy = vi.spyOn(api, "saveAppsAutoUpdate").mockResolvedValue({
      available: true,
      apps: ["ntfy"],
      window: "03:00",
      automation_installed: true,
      automation_id: "app-auto-update",
      automation_version: "1.0.0",
      required_permission: "apps.update",
    });

    render(
      <LanguageProvider>
        <AppAutoUpdateCard installedApps={[{ id: "ntfy", name: "ntfy" }]} />
      </LanguageProvider>,
    );

    const checkbox = await screen.findByLabelText("ntfy");
    fireEvent.click(checkbox);
    fireEvent.click(screen.getByRole("button", { name: "Save schedule" }));

    await screen.findByText(/Install app-auto-update automation/i);
    expect(saveSpy).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Install and enable" }));
    await waitFor(() =>
      expect(saveSpy).toHaveBeenCalledWith({
        apps: ["ntfy"],
        window: "03:00",
        min_channel: "stable",
        confirm_install: true,
      }),
    );
  });

  it("saves chosen minimum stability channel (#1414)", async () => {
    vi.spyOn(api, "fetchAppsAutoUpdate").mockResolvedValue({
      available: true,
      apps: ["ntfy"],
      window: "03:00",
      min_channel: "stable",
      automation_installed: true,
      automation_id: "app-auto-update",
      automation_version: "1.0.0",
      required_permission: "apps.update",
    });
    const saveSpy = vi.spyOn(api, "saveAppsAutoUpdate").mockResolvedValue({
      available: true,
      apps: ["ntfy"],
      window: "03:00",
      min_channel: "beta",
      automation_installed: true,
      automation_id: "app-auto-update",
      automation_version: "1.0.0",
      required_permission: "apps.update",
    });

    render(
      <LanguageProvider>
        <AppAutoUpdateCard installedApps={[{ id: "ntfy", name: "ntfy" }]} />
      </LanguageProvider>,
    );

    const select = await screen.findByLabelText("Minimum stability");
    fireEvent.change(select, { target: { value: "beta" } });
    fireEvent.click(screen.getByRole("button", { name: "Save schedule" }));
    await waitFor(() =>
      expect(saveSpy).toHaveBeenCalledWith({
        apps: ["ntfy"],
        window: "03:00",
        min_channel: "beta",
        confirm_install: false,
      }),
    );
  });

  it("cannot be saved while the hub does not offer it", async () => {
    vi.spyOn(api, "fetchAppsAutoUpdate").mockResolvedValue({
      available: false,
      apps: [],
      window: "03:00",
      automation_installed: false,
      automation_id: "app-auto-update",
      automation_version: "1.0.0",
      required_permission: "apps.update",
    });

    render(
      <LanguageProvider>
        <AppAutoUpdateCard installedApps={[{ id: "ntfy", name: "ntfy" }]} />
      </LanguageProvider>,
    );

    await screen.findByText("Automatic app updates are not available yet.");
    expect(screen.getByRole("button", { name: "Save schedule" })).toHaveProperty("disabled", true);
  });
});
