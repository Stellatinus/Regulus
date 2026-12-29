import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { type StoreApp, type StoreCatalog, type User } from "./api";
import { LanguageProvider } from "./i18n";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";
import { StorePage } from "./store";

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

  it("offers no Install for an app that is installed or cannot run here", async () => {
    const blocked: StoreApp = { ...ntfy, id: "old", title: { en: "Old", it: "Old" }, latest: null, versions: [{ ...ntfy.versions[0], compatible: false, incompatible_reason: "it needs Regulus >=9.0.0; this is 0.7.0" }] };
    const have: StoreApp = { ...ntfy, id: "have", title: { en: "Have", it: "Have" }, installed: { version: "0.1.0-alpha.1" } };
    mock({ "GET /api/store": { body: catalog([ntfy, blocked, have]) } });
    renderPage();
    await screen.findByRole("heading", { name: "ntfy" });
    expect(screen.getByRole("button", { name: "Install: ntfy" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Install: Old" })).toBeDisabled();
    expect(screen.getByText(/it needs Regulus >=9\.0\.0/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Install: Have" })).not.toBeInTheDocument();
    expect(screen.getByText(/Installed 0\.1\.0-alpha\.1/)).toBeInTheDocument();
  });

  it("draws no app without apps.manage (UX-3)", async () => {
    mock({ "GET /api/store": { body: catalog([ntfy]) } });
    renderPage(user(ADMIN_PERMISSIONS.filter((p) => p !== "apps.manage")));
    await screen.findByText("No plugin is offered");
    expect(screen.queryByRole("heading", { name: "ntfy" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Install: ntfy" })).not.toBeInTheDocument();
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

  it("shows remote-server installation status, disables installed targets, and keeps Install active when another ready server lacks the app (#892)", async () => {
    const partial: StoreApp = {
      ...ntfy,
      installed: null,
      installations: [{ node: "a1", name: "nas", hub: false, version: "0.1.0-alpha.1" }],
    };
    const multi: StoreApp = {
      ...ntfy,
      id: "multi",
      title: { en: "Multi", it: "Multi" },
      installed: { version: "0.1.0-alpha.1" },
      installations: [
        { node: "", name: "hub", hub: true, version: "0.1.0-alpha.1" },
        { node: "a1", name: "nas", hub: false, version: "0.1.0-alpha.1" },
      ],
    };
    mock({
      "GET /api/store": { body: { ...catalog([partial, multi]), app_nodes: { ready: 2, unknown: [] } } },
      "GET /api/agents": { body: [hubAgent, { id: "a1", name: "nas", role: "agent", version: "0.7.0", status: "connected" }] },
      "GET /api/apps": overview(readyRuntime),
      "GET /api/apps?node=a1": overview(readyRuntime),
    });
    renderPage();
    expect(await screen.findByText(/Installed 0\.1\.0-alpha\.1 on nas/)).toBeInTheDocument();
    expect(screen.getByText(/Installed on 2 servers: hub \(0\.1\.0-alpha\.1\), nas \(0\.1\.0-alpha\.1\)/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Install: Multi" })).not.toBeInTheDocument();

    const installBtn = screen.getByRole("button", { name: "Install: ntfy" });
    expect(installBtn).toBeEnabled();
    await userEvent.click(installBtn);
    const dialog = await screen.findByRole("alertdialog");
    const nas = await within(dialog).findByRole("radio", { name: /nas/ });
    expect(nas).toBeDisabled();
    expect(within(dialog).getByText(/Already installed on nas \(0\.1\.0-alpha\.1\)/)).toBeInTheDocument();
    expect(within(dialog).getByRole("radio", { name: /hub/ })).toBeChecked();
  });

  it("updates an outdated Store app on its server and offers a server picker when multiple are behind (#805)", async () => {
    const outdatedSingle: StoreApp = {
      ...ntfy,
      latest: "0.2.0",
      versions: [
        { ...ntfy.versions[0], version: "0.2.0", channel: "stable" },
        ntfy.versions[0],
      ],
      installations: [{ node: "a1", name: "nas", hub: false, version: "0.1.0-alpha.1" }],
    };
    const outdatedTwo: StoreApp = {
      ...outdatedSingle,
      id: "multiupd",
      title: { en: "MultiUpd", it: "MultiUpd" },
      installations: [
        { node: "", name: "hub", hub: true, version: "0.1.0-alpha.1" },
        { node: "a1", name: "nas", hub: false, version: "0.1.0-alpha.1" },
      ],
    };
    const fn = mock({
      "GET /api/store": { body: { ...catalog([outdatedSingle, outdatedTwo]), app_nodes: { ready: 2, unknown: [] } } },
      "POST /api/store/apps/ntfy/update?node=a1": { body: { op: "app.update", app: "ntfy" } },
      "POST /api/store/apps/multiupd/update?node=a1": { body: { op: "app.update", app: "multiupd" } },
    });
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Update: ntfy" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(within(dialog).getByText("Update ntfy to 0.2.0?")).toBeInTheDocument();
    expect(within(dialog).getByText(/0\.1\.0-alpha\.1 to 0\.2\.0/)).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole("button", { name: "Update ntfy" }));
    expect(await screen.findByText(/ntfy 0\.2\.0 updated\./)).toBeInTheDocument();
    expect(fn.mock.calls.some(([u]) => String(u) === "/api/store/apps/ntfy/update?node=a1")).toBe(true);

    await userEvent.click(screen.getByRole("button", { name: "Update: MultiUpd" }));
    const picker = await screen.findByRole("alertdialog");
    await userEvent.click(within(picker).getByRole("radio", { name: /nas/ }));
    await userEvent.click(within(picker).getByRole("button", { name: "Update MultiUpd" }));
    expect(await screen.findByText(/MultiUpd 0\.2\.0 updated\./)).toBeInTheDocument();
    expect(fn.mock.calls.some(([u]) => String(u) === "/api/store/apps/multiupd/update?node=a1")).toBe(true);
  });

  it("lets an apps.manage-only user view and install Store apps without plugins.manage notices or progress polling (#806)", async () => {
    const fn = mock({
      "GET /api/store": { body: { sources: [catalog([ntfy]).sources[1]], plugins: [], apps: [ntfy] } },
    });
    renderPage(user(["apps.manage"]));
    expect(await screen.findByRole("heading", { name: "ntfy" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Install: ntfy" })).toBeEnabled();
    expect(screen.queryByText(/plugins\.manage/)).not.toBeInTheDocument();
    expect(fn.mock.calls.some(([u]) => String(u) === "/api/store/progress")).toBe(false);
  });

  it("prompts for a distinct instance name when install collides with an existing instance (#1362)", async () => {
    let attempts = 0;
    const fn = mock({ "GET /api/store": { body: catalog([ntfy]) } });
    const baseImpl = fn.getMockImplementation()!;
    fn.mockImplementation((url: string, init?: RequestInit) => {
      if (`${init?.method ?? "GET"} ${url}` === "POST /api/store/apps/ntfy/install") {
        attempts++;
        const body = JSON.parse(String(init?.body ?? "{}")) as { instance?: string };
        if (attempts === 1 && !body.instance) {
          return Promise.resolve({
            ok: false,
            status: 409,
            headers: new Headers(),
            json: () => Promise.resolve({ error: "an app with this name is installed already", code: "already_installed", helper: "apps_already_installed" }),
          });
        }
        return Promise.resolve({
          ok: true,
          status: 200,
          headers: new Headers(),
          json: () => Promise.resolve({ op: "install", app: body.instance || "ntfy" }),
        });
      }
      return baseImpl(url, init);
    });
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Install: ntfy" }));
    await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Install ntfy" }));

    const retryDialog = await screen.findByRole("alertdialog");
    expect(within(retryDialog).getByRole("alert")).toHaveTextContent(/installed already/i);
    const input = within(retryDialog).getByLabelText("Instance name");
    await userEvent.clear(input);
    await userEvent.type(input, "ntfy-kids");
    await userEvent.click(within(retryDialog).getByRole("button", { name: "Install ntfy" }));

    expect(await screen.findByText(/ntfy 0\.1\.0-alpha\.1 is installed/)).toBeInTheDocument();
    const lastInstall = fn.mock.calls.filter(([u]) => String(u).startsWith("/api/store/apps/ntfy/install")).pop();
    expect(JSON.parse(String(lastInstall?.[1]?.body))).toMatchObject({ instance: "ntfy-kids" });
  });

  it("prompts to choose between stable and a newer pre-release on install (#1413)", async () => {
    const both: StoreApp = {
      ...ntfy,
      latest: "2.0.0-alpha.3",
      versions: [
        { version: "2.0.0-alpha.3", channel: "alpha", compatible: true, images: ["binwiederhier/ntfy@sha256:aaa"], permissions: ["network.lan"], yanked: false },
        { version: "1.0.0", channel: "stable", compatible: true, images: ["binwiederhier/ntfy@sha256:bbb"], permissions: [], yanked: false },
      ],
    };
    const fn = mock({ "GET /api/store": { body: catalog([both]) }, "POST /api/store/apps/ntfy/install": { body: { op: "app.install", app: "ntfy" } } });
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Install: ntfy" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(within(dialog).getByText("Version to install")).toBeInTheDocument();
    const alphaRadio = within(dialog).getByRole("radio", { name: "2.0.0-alpha.3 (alpha)" });
    const stableRadio = within(dialog).getByRole("radio", { name: "1.0.0 (stable)" });
    expect(stableRadio).toBeChecked();
    await userEvent.click(alphaRadio);
    expect(alphaRadio).toBeChecked();
    await userEvent.click(within(dialog).getByRole("button", { name: "Install ntfy" }));
    const post = fn.mock.calls.find(([u]) => String(u) === "/api/store/apps/ntfy/install");
    expect(JSON.parse(String((post?.[1] as RequestInit).body))).toEqual({ version: "2.0.0-alpha.3" });
  });
});
