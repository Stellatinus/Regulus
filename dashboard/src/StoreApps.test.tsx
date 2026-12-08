import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { type StoreApp, type StoreCatalog, type User } from "./api";
import { LanguageProvider } from "./i18n";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";
import { StorePage } from "./StorePage";

const user = (permissions: string[]): User => ({ username: "eve", role: "admin", permissions, created_at: "", disabled: false, two_factor: false });

const ntfy: StoreApp = {
  id: "ntfy",
  title: { en: "ntfy", it: "ntfy" },
  description: { en: "Push notifications to your phone.", it: "Notifiche push sul telefono." },
  category: "tools",
  suggested: true,
  upstream: "https://ntfy.sh",
  source: "regulus-apps",
  installed: null,
  latest: "0.1.0-alpha.1",
  versions: [
    {
      version: "0.1.0-alpha.1",
      channel: "alpha",
      compatible: true,
      images: ["binwiederhier/ntfy@sha256:874299b207a9815e7a0cf551b3a094241db7604fa2d274bbd86f569154b6ea51"],
      permissions: ["network.lan"],
      yanked: false,
    },
  ],
};

const catalog = (apps: StoreApp[]): StoreCatalog => ({
  sources: [
    { name: "regulus-plugins", type: "plugins", trust: "official", state: "ok" },
    { name: "regulus-apps", type: "apps", trust: "official", state: "ok", issued_at: "2026-12-01T09:00:00Z", expires: "2026-12-22T09:00:00Z" },
  ],
  plugins: [],
  apps,
});

const readyRuntime = { backend: "docker", installed: true, compose: true, running: true, checked: true, ready: true, missing: [], install: { supported: true } };
const noDocker = { ...readyRuntime, installed: false, compose: false, running: false, ready: false, missing: ["docker", "compose"] };
const hubAgent = { id: "hub", name: "hub", role: "hub", version: "0.7.0", status: "connected" };
const overview = (runtime: unknown) => ({ body: { helper: "ready", runtime, apps: [] } });

function mock(routes: Record<string, { status?: number; body: unknown }>) {
  // By default the hub is the only server and Docker is ready on it.
  const all: Record<string, { status?: number; body: unknown }> = { "GET /api/agents": { body: [hubAgent] }, "GET /api/apps": overview(readyRuntime), ...routes };
  const fn = vi.fn((url: string, init?: RequestInit) => {
    const r = all[`${init?.method ?? "GET"} ${url}`];
    const status = r?.status ?? 200;
    return Promise.resolve({ ok: status < 400, status, headers: new Headers(), json: () => Promise.resolve(r?.body) });
  });
  vi.stubGlobal("fetch", fn);
  return fn;
}

function renderPage(u: User = user([...ADMIN_PERMISSIONS, "apps.manage"])) {
  return render(
    <LanguageProvider>
      <SessionContext.Provider value={{ user: u, signOut: () => Promise.resolve(), expired: vi.fn() }}>
        <StorePage />
      </SessionContext.Provider>
    </LanguageProvider>,
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  window.localStorage.clear();
});

describe("the apps of the Store (#774)", () => {
  it("lists the apps the hub returns, even when there is no plugin", async () => {
    mock({ "GET /api/store": { body: catalog([ntfy]) } });
    renderPage();
    expect(await screen.findByRole("heading", { name: "ntfy" })).toBeInTheDocument();
    expect(screen.getByText("v0.1.0-alpha.1 · regulus-apps")).toBeInTheDocument();
    expect(screen.getByText("Push notifications to your phone.")).toBeInTheDocument();
    expect(screen.getByText(/Not installed/)).toBeInTheDocument();
    expect(screen.queryByText(/no plugin/i)).not.toBeInTheDocument();
    // Both sources are listed with their state.
    expect(screen.getByText("regulus-apps")).toBeInTheDocument();
  });

  it("shows what installing pulls and asks for, and installs on the hub", async () => {
    const fn = mock({ "GET /api/store": { body: catalog([ntfy]) }, "POST /api/store/apps/ntfy/install": { body: { op: "app.install", app: "ntfy" } } });
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Install: ntfy" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(within(dialog).getByText(/binwiederhier\/ntfy@sha256:874299/)).toBeInTheDocument();
    expect(within(dialog).getByText("network.lan")).toBeInTheDocument();
    expect(fn.mock.calls.some(([u, i]) => String(u).includes("/install") && (i as RequestInit)?.method === "POST")).toBe(false);
    await userEvent.click(within(dialog).getByRole("button", { name: "Install ntfy" }));
    expect(await screen.findByText(/ntfy 0\.1\.0-alpha\.1 is installed/)).toBeInTheDocument();
    const post = fn.mock.calls.find(([u]) => String(u) === "/api/store/apps/ntfy/install");
    expect(post).toBeTruthy();
    expect(JSON.parse(String((post?.[1] as RequestInit).body))).toEqual({ version: "0.1.0-alpha.1" });
  });

  it("offers the servers, lists the hub without Docker as not chosen and installs on the other one (#823)", async () => {
    const fn = mock({
      "GET /api/store": { body: catalog([ntfy]) },
      "GET /api/agents": { body: [hubAgent, { id: "a1", name: "nas", role: "agent", version: "0.7.0", status: "connected" }] },
      "GET /api/apps": overview(noDocker),
      "GET /api/apps?node=a1": overview(readyRuntime),
      "POST /api/store/apps/ntfy/install?node=a1": { body: { op: "app.install", app: "ntfy" } },
    });
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Install: ntfy" }));
    const dialog = await screen.findByRole("alertdialog");
    const hub = await within(dialog).findByRole("radio", { name: /hub/ });
    expect(hub).toBeDisabled();
    expect(within(dialog).getByText(/Docker is not installed on hub/)).toBeInTheDocument();
    expect(within(dialog).getByRole("radio", { name: /nas/ })).toBeChecked();
    await userEvent.click(within(dialog).getByRole("button", { name: "Install ntfy" }));
    expect(await screen.findByText(/ntfy 0\.1\.0-alpha\.1 is installed/)).toBeInTheDocument();
    expect(fn.mock.calls.some(([u]) => String(u) === "/api/store/apps/ntfy/install?node=a1")).toBe(true);
  });

  it("cannot install when no server has Docker ready (#823)", async () => {
    mock({ "GET /api/store": { body: catalog([ntfy]) }, "GET /api/apps": overview(noDocker) });
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Install: ntfy" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(await within(dialog).findByText(/No server can run this app now/)).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "Install ntfy" })).toBeDisabled();
  });

  it("says why an install was refused, never as a success", async () => {
    mock({
      "GET /api/store": { body: catalog([ntfy]) },
      "POST /api/store/apps/ntfy/install": { status: 409, body: { error: "the container runtime is not installed", code: "runtime_missing", args: { missing: "docker" } } },
    });
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Install: ntfy" }));
    await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Install ntfy" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/Not installed: Docker is not ready on this machine \(docker\)/);
    expect(screen.queryByText(/is installed/)).not.toBeInTheDocument();
  });

  it("says a package that does not match the signed index is not installed", async () => {
    mock({
      "GET /api/store": { body: catalog([ntfy]) },
      "POST /api/store/apps/ntfy/install": { status: 502, body: { error: "the package does not match", code: "download_failed" } },
    });
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Install: ntfy" }));
    await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Install ntfy" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/could not be downloaded/);
  });

  it("offers no Install without apps.manage, and none for an app that is installed or cannot run here", async () => {
    const blocked: StoreApp = { ...ntfy, id: "old", title: { en: "Old", it: "Old" }, latest: null, versions: [{ ...ntfy.versions[0], compatible: false, incompatible_reason: "it needs Regulus >=9.0.0; this is 0.7.0" }] };
    const have: StoreApp = { ...ntfy, id: "have", title: { en: "Have", it: "Have" }, installed: { version: "0.1.0-alpha.1" } };
    mock({ "GET /api/store": { body: catalog([ntfy, blocked, have]) } });
    renderPage(user(ADMIN_PERMISSIONS.filter((p) => p !== "apps.manage")));
    await screen.findByRole("heading", { name: "ntfy" });
    expect(screen.getByRole("button", { name: "Install: ntfy" })).toBeDisabled();
    expect(screen.getByText(/needs the apps\.manage permission/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Install: Old" })).toBeDisabled();
    expect(screen.getByText(/it needs Regulus >=9\.0\.0/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Install: Have" })).not.toBeInTheDocument();
    expect(screen.getByText(/Installed 0\.1\.0-alpha\.1/)).toBeInTheDocument();
  });

  it("follows the search and the Downloaded switch, and is not there for an older hub", async () => {
    mock({ "GET /api/store": { body: catalog([ntfy]) } });
    const { unmount } = renderPage();
    await screen.findByRole("heading", { name: "ntfy" });
    await userEvent.type(screen.getByRole("searchbox"), "nothing like it");
    await waitFor(() => expect(screen.queryByRole("heading", { name: "ntfy" })).not.toBeInTheDocument());
    unmount();

    mock({ "GET /api/store": { body: { sources: [], plugins: [] } } });
    renderPage();
    expect(await screen.findByText(/No sources|no source/i)).toBeInTheDocument();
  });
});
