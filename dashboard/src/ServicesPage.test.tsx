import { render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { User } from "./api";
import { LanguageProvider } from "./i18n";
import { ServicesPage } from "./ServicesPage";
import { SessionContext } from "./session";
import { VIEWER_PERMISSIONS } from "./test-users";

afterEach(() => vi.unstubAllGlobals());

// GET /api/plugins needs plugins.manage (#1266): who only manages apps must not
// ask for it, so that they see no error and no list of plugins.
describe("ServicesPage without plugins.manage", () => {
  it("does not read the plugins of the hub", async () => {
    const fetchMock = vi.fn<(path: string) => Promise<unknown>>(() => Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve([]) }));
    vi.stubGlobal("fetch", fetchMock);
    const user: User = { username: "ada", role: "apps", permissions: [...VIEWER_PERMISSIONS, "apps.manage"], created_at: "", disabled: false, two_factor: false };
    render(
      <LanguageProvider>
        <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>
          <ServicesPage />
        </SessionContext.Provider>
      </LanguageProvider>,
    );
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalled());
    expect(fetchMock.mock.calls.map(([path]) => path)).not.toContain("/api/plugins");
    expect(screen.queryByRole("region", { name: /^Plugins/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
});
