import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import { LanguageProvider } from "../i18n";
import { AppSettingsDialog } from "./AppSettingsDialog";
import * as api from "../api";

describe("AppSettingsDialog", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("masks set secrets and warns when a change requires recreate", async () => {
    vi.spyOn(api, "fetchAppSettings").mockResolvedValue({
      id: "ntfy",
      kind: "store",
      fields: [
        { id: "port", label_en: "Port", label_it: "Porta", type: "port", value: "8085", requires_recreate: true },
        { id: "api_key", label_en: "API Key", label_it: "Chiave API", type: "secret", secret_set: true, requires_recreate: true },
      ],
    });
    const applySpy = vi.spyOn(api, "applyAppSettings").mockResolvedValue({
      id: "ntfy",
      recreate_needed: true,
      changed_fields: ["port"],
    });

    const onClose = vi.fn();
    const onSaved = vi.fn();

    render(
      <LanguageProvider>
        <AppSettingsDialog appId="ntfy" appName="ntfy" onClose={onClose} onSaved={onSaved} />
      </LanguageProvider>,
    );

    await screen.findByText(/Secret is set/);
    const portInput = screen.getByDisplayValue("8085");
    fireEvent.change(portInput, { target: { value: "8090" } });

    await screen.findByText(/recreate the container/i);
    fireEvent.click(screen.getByRole("button", { name: "Save settings" }));

    await waitFor(() => expect(applySpy).toHaveBeenCalledWith("ntfy", { port: "8090", api_key: "" }, undefined));
    expect(onSaved).toHaveBeenCalled();
  });
});
