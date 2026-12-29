// @ts-expect-error the dashboard has no Node type definitions; vitest runs in Node
import { readFileSync } from "node:fs";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, type AppsApp, type AppsNodeRuntime, type AppsRuntimeOp, type AppsCheck, type AppsOverview, type AppsRuntime, type User } from "./api";
import { appsErrorText, AppsPanel, APPS_PERMISSION, findingText } from "./apps";
import { en } from "./i18n/en";
import { it as itTexts } from "./i18n/it";
import { LanguageProvider } from "./i18n";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS, VIEWER_PERMISSIONS } from "./test-users";

const user = (permissions: string[]): User => ({ username: "eve", role: "admin", permissions, created_at: "", disabled: false, two_factor: false });

const runtime = (over: Partial<AppsRuntime> = {}): AppsRuntime => ({
  backend: "docker",
  installed: false,
  compose: false,
  running: false,
  checked: false,
  ready: false,
  missing: ["docker"],
  install: { supported: true, manager: "apt", distro: "Ubuntu 24.04 LTS", packages: ["docker.io"], compose_packages: ["docker-compose-v2", "docker-compose-plugin"] },
  ...over,
});
const ready = (): AppsRuntime => runtime({ installed: true, compose: true, running: true, checked: true, ready: true, missing: [], version: "27.3.1", compose_version: "2.29.7" });
const overview = (over: Partial<AppsOverview> = {}): AppsOverview => ({ helper: "ready", runtime: runtime(), apps: [], ...over });
const app = (over: Partial<AppsApp> = {}): AppsApp => ({ id: "whoami", custom: true, installed_at: "2026-12-05T10:00:00Z", status: "running", ports: [{ service: "whoami", host: "18080", container: "80", protocol: "tcp" }], ...over });

type Routes = Record<string, { status?: number; body: unknown } | (() => { status?: number; body: unknown })>;
function mock(routes: Routes) {
  const fn = vi.fn((url: string, init?: RequestInit) => {
    const key = `${init?.method ?? "GET"} ${url}`;
    const entry = routes[key];
    const r = typeof entry === "function" ? entry() : entry;
    const status = r?.status ?? 200;
    return Promise.resolve({ ok: status < 400, status, headers: new Headers(), json: () => Promise.resolve(r?.body) });
  });
  vi.stubGlobal("fetch", fn);
  return fn;
}
const calls = (fn: ReturnType<typeof vi.fn>) => fn.mock.calls.map((c) => `${(c[1] as RequestInit | undefined)?.method ?? "GET"} ${c[0] as string}`);

function renderPanel(u: User = user(ADMIN_PERMISSIONS)) {
  return render(
    <LanguageProvider>
      <SessionContext.Provider value={{ user: u, signOut: () => Promise.resolve(), expired: vi.fn() }}>
        <AppsPanel />
      </SessionContext.Provider>
    </LanguageProvider>,
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  window.localStorage.clear();
});

describe("AppsPanel servers", () => {
  const server = (id: string, role: string, name: string) => ({ id, role, name, version: "1", status: "connected" });

  it("shows all servers' apps by default with node badges, and filters when a server is chosen", async () => {
    const fn = mock({
      "GET /api/agents": { body: [server("local", "hub", "Hub"), server("n2", "agent", "Node two")] },
      "GET /api/apps": { body: overview() },
      "GET /api/apps?node=n2": { body: overview({ runtime: ready(), apps: [app({ id: "remote-app" })] }) },
      "POST /api/apps/remote-app/stop?node=n2": { body: { op: "app.stop" } },
    });
    renderPanel();
    expect(await screen.findByText("remote-app")).toBeInTheDocument();
    expect(screen.getByText("Node two", { selector: ".badge" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /Stop/ }));
    await waitFor(() => expect(calls(fn)).toContain("POST /api/apps/remote-app/stop?node=n2"));
    await userEvent.selectOptions(screen.getByRole("combobox"), "Hub (the hub)");
    expect(await screen.findByText(/Docker is not installed/)).toBeInTheDocument();
  });

  it("says why a server cannot be used", async () => {
    mock({
      "GET /api/agents": { body: [server("local", "hub", "Hub"), server("n2", "agent", "Node two")] },
      "GET /api/apps": { body: overview() },
      "GET /api/apps?node=n2": { body: overview({ helper: "agent_too_old" }) },
    });
    renderPanel();
    await userEvent.selectOptions(await screen.findByRole("combobox"), "Node two");
    expect(await screen.findByText(/too old for apps/)).toBeInTheDocument();
  });
});

describe("AppsPanel runtime card", () => {
  it("shows nothing and asks nothing of a person without apps.manage", () => {
    const fn = mock({});
    const { container } = renderPanel(user(VIEWER_PERMISSIONS));
    expect(container).toBeEmptyDOMElement();
    expect(fn).not.toHaveBeenCalled();
    expect(ADMIN_PERMISSIONS).toContain(APPS_PERMISSION);
  });

  it("offers to install Docker when it is missing, and lists what will be installed before doing it", async () => {
    const fn = mock({ "GET /api/apps": { body: overview() }, "POST /api/apps/runtime/install": { body: { op: "runtime.install" } } });
    renderPanel();
    expect(await screen.findByText(/Docker is not installed/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Install Docker" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("docker.io")).toBeInTheDocument();
    expect(within(dialog).getByText(/docker-compose-v2, docker-compose-plugin/)).toBeInTheDocument();
    expect(within(dialog).getByText(/Ubuntu 24\.04 LTS \(apt\)/)).toBeInTheDocument();
    // Nothing is installed by opening the dialog.
    expect(calls(fn)).not.toContain("POST /api/apps/runtime/install");
    await userEvent.click(within(dialog).getByRole("button", { name: "Install" }));
    await waitFor(() => expect(calls(fn)).toContain("POST /api/apps/runtime/install"));
    expect(await screen.findByText("Docker is installed and running.")).toBeInTheDocument();
  });

  it("cancelling the confirmation installs nothing", async () => {
    const fn = mock({ "GET /api/apps": { body: overview() } });
    renderPanel();
    await userEvent.click(await screen.findByRole("button", { name: "Install Docker" }));
    await userEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Cancel" }));
    expect(calls(fn).filter((c) => c.startsWith("POST"))).toEqual([]);
  });

  it("says an unsupported system is not supported and offers no install", async () => {
    mock({ "GET /api/apps": { body: overview({ runtime: runtime({ install: { supported: false, distro: "Arch Linux", reason: "x" } }) }) } });
    renderPanel();
    expect(await screen.findByText(/Debian, Ubuntu and Fedora only \(Arch Linux\)/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Install Docker" })).not.toBeInTheDocument();
  });

  it("offers Compose alone when only the plugin is missing", async () => {
    mock({ "GET /api/apps": { body: overview({ runtime: runtime({ installed: true, version: "26.0.0", missing: ["compose"] }) }) } });
    renderPanel();
    expect(await screen.findByText(/Compose plugin is missing/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Install Compose" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).queryByText("docker.io")).not.toBeInTheDocument();
    expect(within(dialog).getByText(/docker-compose-v2/)).toBeInTheDocument();
  });

  it("asks the helper to look at the daemon the first time, and shows it ready", async () => {
    const fn = mock({
      "GET /api/apps": { body: overview({ runtime: runtime({ installed: true, compose: true, version: "27.3.1", compose_version: "2.29.7", missing: [] }) }) },
      "POST /api/apps/refresh": { body: overview({ runtime: ready() }) },
    });
    renderPanel();
    expect(await screen.findByText("Docker 27.3.1 and Compose 2.29.7 are ready.")).toBeInTheDocument();
    expect(calls(fn).filter((c) => c === "POST /api/apps/refresh")).toHaveLength(1);
  });

  it("tells how to start a daemon that is not running", async () => {
    mock({ "GET /api/apps": { body: overview({ runtime: runtime({ installed: true, compose: true, checked: true, running: false, version: "27.3.1", missing: ["daemon"] }) }) } });
    renderPanel();
    expect(await screen.findByText(/sudo systemctl enable --now docker/)).toBeInTheDocument();
  });

  it("says before anyone tries that the helper is missing, with the command, and changes nothing is offered", async () => {
    mock({ "GET /api/apps": { body: overview({ helper: "helper_missing" }) } });
    renderPanel();
    expect(await screen.findByRole("alert")).toHaveTextContent("sudo regulus host-sync");
    expect(screen.getByRole("button", { name: "Install Docker" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Add a custom app" })).toBeDisabled();
  });

  it("shows an error when the hub says apps are off", async () => {
    mock({ "GET /api/apps": { status: 409, body: { error: "apps are not available on this hub", code: "apps_off" } } });
    renderPanel();
    expect(await screen.findByRole("alert")).toHaveTextContent(/could not be read/);
  });
});

describe("AppsPanel installed apps", () => {
  const base = (apps: AppsApp[]) => ({ "GET /api/apps": { body: overview({ runtime: ready(), apps }) } });

  it("lists the apps with their state and the actions that make sense", async () => {
    mock(base([app(), app({ id: "other", status: "stopped", custom: false, title: "Other", ports: [] })]));
    renderPanel();
    const row = (await screen.findByText("whoami")).closest("section")!;
    expect(within(row).getByText("Running")).toBeInTheDocument();
    expect(within(row).getByText("Custom")).toBeInTheDocument();
    expect(within(row).getByText("18080→80/tcp")).toBeInTheDocument();
    expect(within(row).queryByRole("button", { name: /^Start/ })).not.toBeInTheDocument();
    expect(within(row).getByRole("button", { name: "Stop: whoami" })).toBeInTheDocument();
    const other = screen.getByText("Other").closest("section")!;
    expect(within(other).getByText("Stopped")).toBeInTheDocument();
    expect(within(other).getByRole("button", { name: "Start: Other" })).toBeInTheDocument();
    expect(within(other).queryByRole("button", { name: /^Stop/ })).not.toBeInTheDocument();
  });

  it("stops an app and reads the list again", async () => {
    let status: AppsApp["status"] = "running";
    const fn = mock({
      "GET /api/apps": () => ({ body: overview({ runtime: ready(), apps: [app({ status })] }) }),
      "POST /api/apps/whoami/stop": () => {
        status = "stopped";
        return { body: { op: "app.stop" } };
      },
    });
    renderPanel();
    await userEvent.click(await screen.findByRole("button", { name: "Stop: whoami" }));
    expect(await screen.findByText("Stopped")).toBeInTheDocument();
    expect(calls(fn)).toContain("POST /api/apps/whoami/stop");
  });

  it("shows why a change failed, with what the command printed", async () => {
    mock({
      ...base([app({ status: "stopped" })]),
      "POST /api/apps/whoami/start": { status: 502, body: { error: "docker compose up failed", code: "helper_failed", args: { helper_code: "apps_failed", output: "pull access denied" } } },
    });
    renderPanel();
    await userEvent.click(await screen.findByRole("button", { name: "Start: whoami" }));
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(/The change failed/);
    expect(within(alert).getByText("pull access denied")).toBeInTheDocument();
  });

  it("removing keeps the data by default and sends no deletion", async () => {
    const fn = mock({ ...base([app()]), "DELETE /api/apps/whoami": { body: { op: "app.remove" } } });
    renderPanel();
    await userEvent.click(await screen.findByRole("button", { name: "Remove: whoami" }));
    const dialog = await screen.findByRole("dialog");
    await userEvent.click(within(dialog).getByRole("button", { name: "Remove" }));
    await waitFor(() => expect(calls(fn)).toContain("DELETE /api/apps/whoami"));
  });

  it("deleting the data needs the typed name", async () => {
    const fn = mock({ ...base([app()]), "DELETE /api/apps/whoami?delete_data=true&confirm=whoami": { body: { op: "app.remove" } } });
    renderPanel();
    await userEvent.click(await screen.findByRole("button", { name: "Remove: whoami" }));
    const dialog = await screen.findByRole("dialog");
    await userEvent.click(within(dialog).getByRole("radio", { name: /Delete the data too/ }));
    const yes = within(dialog).getByRole("button", { name: "Remove" });
    expect(yes).toBeDisabled();
    await userEvent.type(within(dialog).getByLabelText(/Type whoami/), "whoam");
    expect(yes).toBeDisabled();
    await userEvent.type(within(dialog).getByLabelText(/Type whoami/), "i");
    expect(yes).toBeEnabled();
    await userEvent.click(yes);
    await waitFor(() => expect(calls(fn)).toContain("DELETE /api/apps/whoami?delete_data=true&confirm=whoami"));
  });

  it("accepts the app id case-insensitively when confirming data deletion (#1427)", async () => {
    const fn = mock({ ...base([app({ id: "ntfy", title: "ntfy" })]), "DELETE /api/apps/ntfy?delete_data=true&confirm=ntfy": { body: { op: "app.remove" } } });
    renderPanel();
    await userEvent.click(await screen.findByRole("button", { name: "Remove: ntfy" }));
    const dialog = await screen.findByRole("dialog");
    await userEvent.click(within(dialog).getByRole("radio", { name: /Delete the data too/ }));
    const yes = within(dialog).getByRole("button", { name: "Remove" });
    expect(yes).toBeDisabled();
    await userEvent.type(within(dialog).getByLabelText(/Type ntfy/), " NTFY ");
    expect(yes).toBeEnabled();
    await userEvent.click(yes);
    await waitFor(() => expect(calls(fn)).toContain("DELETE /api/apps/ntfy?delete_data=true&confirm=ntfy"));
  });
});

describe("AppsPanel custom app", () => {
  const WHOAMI = "services:\n  whoami:\n    image: traefik/whoami:v1.10\n";
  const accepted: AppsCheck = {
    ok: true,
    id: "whoami",
    findings: [{ level: "warning", code: "image_not_pinned", service: "whoami", message: "en", args: { service: "whoami", value: "traefik/whoami:v1.10" } }],
    summary: { services: ["whoami"], images: ["traefik/whoami:v1.10"], ports: [{ service: "whoami", host: "18080", container: "80", protocol: "tcp" }], volumes: [{ service: "whoami", kind: "named", source: "data", target: "/data" }], requires: ["container-runtime"] },
  };
  const refused: AppsCheck = {
    ok: false,
    id: "x1",
    findings: [{ level: "error", code: "refused_key", service: "s", message: "en", args: { service: "s", key: "privileged", why: "privileged mode gives the container the whole machine" } }],
    summary: { services: ["s"], images: [], ports: [], volumes: [], requires: [] },
  };

  async function fill(name: string, compose: string) {
    await userEvent.click(await screen.findByRole("button", { name: "Add a custom app" }));
    const dialog = await screen.findByRole("dialog");
    await userEvent.type(within(dialog).getByLabelText("Name"), name);
    await userEvent.click(within(dialog).getByLabelText("Compose file"));
    await userEvent.paste(compose);
    return dialog;
  }

  it("cannot install before a check, shows warnings and the summary, then installs", async () => {
    const fn = mock({
      "GET /api/apps": { body: overview({ runtime: ready() }) },
      "POST /api/apps/custom/check": { body: accepted },
      "POST /api/apps/custom": { body: { op: "app.install", app: "whoami" } },
    });
    renderPanel();
    const dialog = await fill("whoami", WHOAMI);
    const install = within(dialog).getByRole("button", { name: "Install" });
    expect(install).toBeDisabled();
    await userEvent.click(within(dialog).getByRole("button", { name: "Check" }));
    expect(await within(dialog).findByText("This file can be installed.")).toBeInTheDocument();
    expect(within(dialog).getByText(/chosen by a tag, which can move/)).toBeInTheDocument();
    expect(within(dialog).getByText("18080→80/tcp")).toBeInTheDocument();
    expect(within(dialog).getByText("data → /data")).toBeInTheDocument();
    expect(install).toBeEnabled();
    await userEvent.click(install);
    expect(await screen.findByText("whoami is installed.")).toBeInTheDocument();
    const body = JSON.parse((fn.mock.calls.find((c) => (c[1] as RequestInit | undefined)?.method === "POST" && c[0] === "/api/apps/custom")![1] as RequestInit).body as string);
    expect(body).toEqual({ name: "whoami", compose: WHOAMI });
  });

  it("a refused file lists what is wrong and cannot be installed", async () => {
    mock({ "GET /api/apps": { body: overview({ runtime: ready() }) }, "POST /api/apps/custom/check": { body: refused } });
    renderPanel();
    const dialog = await fill("x1", "services:\n  s:\n    privileged: true\n");
    await userEvent.click(within(dialog).getByRole("button", { name: "Check" }));
    expect(await within(dialog).findByText(/This file is refused as a whole/)).toBeInTheDocument();
    expect(within(dialog).getByText(/privileged is refused \(privileged mode gives the container the whole machine\)/)).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "Install" })).toBeDisabled();
  });

  it("editing the file after a check asks for a new check", async () => {
    mock({ "GET /api/apps": { body: overview({ runtime: ready() }) }, "POST /api/apps/custom/check": { body: accepted } });
    renderPanel();
    const dialog = await fill("whoami", WHOAMI);
    await userEvent.click(within(dialog).getByRole("button", { name: "Check" }));
    await within(dialog).findByText("This file can be installed.");
    await userEvent.type(within(dialog).getByLabelText("Compose file"), "#");
    expect(within(dialog).getByText(/check it again before installing/)).toBeInTheDocument();
    expect(within(dialog).getByRole("button", { name: "Install" })).toBeDisabled();
  });

  it("does not allow a check with an invalid name", async () => {
    mock({ "GET /api/apps": { body: overview({ runtime: ready() }) } });
    renderPanel();
    const dialog = await fill("Bad Name", WHOAMI);
    expect(within(dialog).getByRole("button", { name: "Check" })).toBeDisabled();
  });

  it("keeps the dialog open and says why when the install is refused", async () => {
    mock({
      "GET /api/apps": { body: overview({ runtime: ready() }) },
      "POST /api/apps/custom/check": { body: accepted },
      "POST /api/apps/custom": { status: 409, body: { error: "x", code: "already_installed" } },
    });
    renderPanel();
    const dialog = await fill("whoami", WHOAMI);
    await userEvent.click(within(dialog).getByRole("button", { name: "Check" }));
    await within(dialog).findByText("This file can be installed.");
    await userEvent.click(within(dialog).getByRole("button", { name: "Install" }));
    expect(await within(dialog).findByText("An app with this name is installed already.")).toBeInTheDocument();
  });
});

describe("texts", () => {
  it("translates the refusals of the apps and falls back to the hub's text", () => {
    const t = (key: string, p?: Record<string, string | number>) => (en as Record<string, string>)[key]?.replace(/\{(\w+)\}/g, (_, k: string) => String(p?.[k] ?? "")) ?? key;
    const err = (code: string, args?: Record<string, string>) => new ApiError(409, "english", code, undefined, undefined, args);
    expect(appsErrorText(t as never, err("runtime_missing", { missing: "docker" })).text).toBe("Docker is not ready on this machine (docker).");
    expect(appsErrorText(t as never, err("helper_failed", { helper_code: "apps_not_supported" })).text).toMatch(/not supported yet/);
    expect(appsErrorText(t as never, err("helper_failed", { helper_code: "who_knows", output: "boom" }))).toEqual({ text: "The change failed: english", output: "boom" });
    expect(appsErrorText(t as never, new Error("plain")).text).toBe("plain");
    expect(findingText(t as never, { level: "error", code: "from_the_future", message: "the English text" })).toBe("the English text");
  });

  it("has a text in both languages for every code of the validator and the helper", () => {
    const go = (f: string) => readFileSync(`../internal/apps/${f}`, "utf8") as string;
    const findings = [...go("manifest.go").matchAll(/^\tCode\w+\s+= "(\w+)"/gm)].map((m) => m[1]);
    const helper = [...go("helper.go").matchAll(/^\tCode\w+\s+= "(apps_\w+)"/gm)].map((m) => m[1]);
    const service = [...go("service.go").matchAll(/^\tErr\w+\s+= "(\w+)"/gm)].map((m) => m[1]);
    expect(findings.length).toBeGreaterThan(20);
    expect(helper.length).toBeGreaterThan(8);
    expect(service.length).toBeGreaterThan(5);
    for (const code of findings) {
      expect(en, `finding ${code}`).toHaveProperty(`apps.finding.${code}`);
      expect(itTexts, `finding ${code} in Italian`).toHaveProperty(`apps.finding.${code}`);
    }
    for (const code of helper.filter((c) => c !== "apps_failed" && c !== "apps_invalid_request" && c !== "apps_unknown_op")) {
      expect(en, `helper ${code}`).toHaveProperty(`apps.error.helper.${code}`);
    }
    for (const code of service) {
      expect(en, `error ${code}`).toHaveProperty(`apps.error.${code}`);
    }
  });
});

// #794: the section is a title with a count over a grid of cards, not a card.
describe("AppsPanel as a section", () => {
  it("is a heading with the number of apps, and no card wraps the section", async () => {
    mock({ "GET /api/apps": { body: overview({ runtime: ready(), apps: [app(), app({ id: "other", title: "Other" })] }) } });
    const { container } = renderPanel();
    const heading = await screen.findByRole("heading", { level: 2, name: /^Apps\s*2$/ });
    expect(heading).toBeInTheDocument();
    expect(container.querySelector(".apps-panel.panel")).toBeNull();
    expect(container.querySelector(".apps-grid")).not.toBeNull();
    // The actions of the section are in its head.
    expect(screen.getByRole("button", { name: "Add a custom app" })).toBeInTheDocument();
  });
});

// #795: one blue box about every machine.
describe("AppsPanel no-Docker notice", () => {
  const nodeRt = (id: string, over: Partial<AppsNodeRuntime> = {}): AppsNodeRuntime => ({ id, known: true, runtime: runtime(), ...over });
  const agent = (id: string, name: string, role = "agent") => ({ id, name, hostname: name, role, update_only: false });
  const withNodes = (nodes: AppsNodeRuntime[]) => ({
    "GET /api/apps": { body: overview({ runtime: ready() }) },
    "GET /api/apps/runtimes": { body: { nodes } },
    "GET /api/agents": { body: [agent("hub1", "Hub", "hub"), agent("n1", "Ubu server (lab)"), agent("n2", "second server")] },
  });

  it("shows nothing when every machine has Docker", async () => {
    mock(withNodes([nodeRt("", { runtime: ready() }), nodeRt("n1", { runtime: ready() })]));
    renderPanel();
    await screen.findByRole("heading", { level: 2, name: /Apps/ });
    await waitFor(() => expect(screen.queryByText(/Docker is not installed on:/)).not.toBeInTheDocument());
  });

  it("lists one machine without Docker, and says no app can be installed there", async () => {
    mock(withNodes([nodeRt("", { runtime: ready() }), nodeRt("n1")]));
    renderPanel();
    const box = (await screen.findByText(/Docker is not installed on:/)).closest(".notice")!;
    expect(within(box as HTMLElement).getByRole("button", { name: "Open the install step of Ubu server (lab)" })).toBeInTheDocument();
    expect(box).toHaveTextContent("Apps cannot be installed on these machines");
    // It says which package comes before the confirmation.
    expect(box).toHaveTextContent("docker.io");
  });

  it("lists several, and a name opens that machine's install step", async () => {
    const fn = mock({ ...withNodes([nodeRt("n1"), nodeRt("n2")]), "GET /api/apps?node=n2": { body: overview() } });
    renderPanel();
    await userEvent.click(await screen.findByRole("button", { name: "Open the install step of second server" }));
    await waitFor(() => expect(calls(fn)).toContain("GET /api/apps?node=n2"));
    expect(screen.getByRole("button", { name: "Open the install step of Ubu server (lab)" })).toBeInTheDocument();
  });

  it("says a machine that has not reported is unknown, not without Docker", async () => {
    mock(withNodes([nodeRt("n1", { known: false }), nodeRt("", { runtime: ready() })]));
    renderPanel();
    const box = (await screen.findByText(/Not known yet/)).closest(".notice")!;
    expect(box).not.toHaveTextContent("Docker is not installed on:");
    expect(within(box as HTMLElement).getByText("Ubu server (lab)")).toBeInTheDocument();
  });
});

// #796: the install is the hub's state, not the page's.
describe("AppsPanel install state", () => {
  const op = (over: Partial<AppsRuntimeOp> = {}): AppsRuntimeOp => ({ op: "runtime.install", state: "running", step: "working", started_at: "2026-12-06T10:00:00Z", ...over });

  it("shows an install that is running when the page is opened (a reload), with nothing to press", async () => {
    mock({ "GET /api/apps": { body: overview({ runtime_op: op() }) } });
    renderPanel();
    expect(await screen.findByText("Installing Docker…")).toBeInTheDocument();
    expect(screen.getByText(/You can leave or reload this page/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Install Docker" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Add a custom app" })).toBeDisabled();
  });

  it("follows the install until it ends and then says ready, with no click", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let phase = 0;
    const fn = mock({
      "GET /api/apps": () => ({ body: phase === 0 ? overview({ runtime_op: op() }) : overview({ runtime: runtime({ installed: true, compose: true, version: "29.1.3", compose_version: "2.40.3", missing: [] }), runtime_op: op({ state: "done" }) }) }),
      "POST /api/apps/refresh": () => ({ body: overview({ runtime: ready(), runtime_op: op({ state: "done" }) }) }),
    });
    renderPanel();
    expect(await screen.findByText("Installing Docker…")).toBeInTheDocument();
    phase = 1;
    await vi.advanceTimersByTimeAsync(3100);
    expect(await screen.findByText("Docker 27.3.1 and Compose 2.29.7 are ready.")).toBeInTheDocument();
    expect(calls(fn)).toContain("POST /api/apps/refresh");
    vi.useRealTimers();
  });

  it("says why an install failed", async () => {
    mock({ "GET /api/apps": { body: overview({ runtime_op: op({ state: "failed", code: "helper_failed", helper_code: "apps_failed", message: "apt failed" }) }) } });
    renderPanel();
    expect(await screen.findByText(/The installation of Docker did not finish/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Install Docker" })).toBeInTheDocument();
  });

  it("never says ready while the daemon is down, even right after an install", async () => {
    mock({ "GET /api/apps": { body: overview({ runtime: runtime({ installed: true, compose: true, checked: true, running: false, ready: false, version: "29.1.3", compose_version: "2.40.3", missing: ["daemon"] }), runtime_op: op({ state: "done" }) }) } });
    renderPanel();
    expect(await screen.findByText(/service is not running/)).toBeInTheDocument();
    expect(screen.queryByText(/are ready/)).not.toBeInTheDocument();
  });
});

describe("AppsPanel R1 fixes (#895, #894, #893, #845, #805)", () => {
  it("shows a non-empty confirmation after Stop and Remove, and removes the app from the list (#895, #896)", async () => {
    let apps = [app({ id: "whoami", status: "running" })];
    mock({
      "GET /api/apps": () => ({ body: overview({ runtime: ready(), apps }) }),
      "POST /api/apps/whoami/stop": () => {
        apps = [app({ id: "whoami", status: "stopped" })];
        return { body: { op: "app.stop" } };
      },
      "DELETE /api/apps/whoami": () => {
        apps = [];
        return { body: { op: "app.remove" } };
      },
    });
    renderPanel();
    await userEvent.click(await screen.findByRole("button", { name: "Stop: whoami" }));
    expect(await screen.findByRole("status")).toHaveTextContent("whoami stopped.");
    await userEvent.click(screen.getByRole("button", { name: "Remove: whoami" }));
    await userEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Remove" }));
    expect(await screen.findByRole("status")).toHaveTextContent("whoami removed; its data was kept.");
    expect(screen.queryByRole("button", { name: "Remove: whoami" })).not.toBeInTheDocument();
  });

  it("lists concrete containers, volumes, app directory, and unused vs shared images in RemoveDialog (#894)", async () => {
    const a1 = app({
      id: "whoami",
      images: ["repo/whoami@sha256:111", "repo/shared@sha256:222"],
      volumes: [{ service: "whoami", kind: "named", source: "whoami_data", target: "/data" }],
    });
    const a2 = app({ id: "peer", images: ["repo/shared@sha256:222"] });
    const fn = mock({
      "GET /api/apps": { body: overview({ runtime: ready(), apps: [a1, a2] }) },
      "DELETE /api/apps/whoami?delete_data=true&confirm=whoami": { body: { op: "app.remove" } },
    });
    renderPanel();
    await userEvent.click(await screen.findByRole("button", { name: "Remove: whoami" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(/regulus-whoami/)).toBeInTheDocument();
    expect(within(dialog).getByText(/Kept: app files, secrets, images, and volumes \(whoami_data\)\./)).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole("radio", { name: /Delete the data too/ }));
    expect(within(dialog).getByText(/\/var\/lib\/regulus-apps\/whoami, secrets, and volumes \(whoami_data\)/)).toBeInTheDocument();
    expect(within(dialog).getByText(/Unused images deleted.*repo\/whoami@sha256:111/)).toBeInTheDocument();
    expect(within(dialog).getByText(/Shared images kept.*repo\/shared@sha256:222/)).toBeInTheDocument();
    await userEvent.type(within(dialog).getByLabelText(/Type whoami/), "whoami");
    await userEvent.click(within(dialog).getByRole("button", { name: "Remove" }));
    expect(await screen.findByRole("status")).toHaveTextContent("whoami and its data were deleted.");
    expect(calls(fn)).toContain("DELETE /api/apps/whoami?delete_data=true&confirm=whoami");
  });

  it("draws an Open button on apps with publish and disables it with a reason when unreachable (#893)", async () => {
    const openSpy = vi.spyOn(window, "open").mockImplementation(() => null);
    try {
      const localApp = app({
        id: "okapp",
        title: "Ok App",
        status: "running",
        ports: [{ service: "web", host: "18080", container: "80", protocol: "tcp", bind_address: "0.0.0.0" }],
        publish: { host: "0.0.0.0", port: 80, path: "/ui" },
      });
      const stoppedApp = app({
        id: "stoppedapp",
        title: "Stopped App",
        status: "stopped",
        ports: [{ service: "web", host: "18081", container: "80", protocol: "tcp" }],
        publish: { host: "0.0.0.0", port: 80 },
      });
      const noPortApp = app({
        id: "noportapp",
        title: "No Port App",
        status: "running",
        ports: [],
        publish: { host: "0.0.0.0", port: 9090 },
      });
      const remoteLoopback = app({
        id: "loopapp",
        title: "Loop App",
        status: "running",
        ports: [{ service: "web", host: "18082", container: "80", protocol: "tcp", bind_address: "127.0.0.1" }],
        publish: { host: "127.0.0.1", port: 80 },
      });
      const remoteNoAddr = app({
        id: "noaddr",
        title: "No Addr",
        status: "running",
        ports: [{ service: "web", host: "18083", container: "80", protocol: "tcp", bind_address: "0.0.0.0" }],
        publish: { host: "0.0.0.0", port: 80 },
      });
      const agent = (id: string, name: string, role = "agent") => ({ id, name, hostname: name, role, update_only: false });
      const remoteOk = app({
        id: "remok",
        title: "Remote Ok",
        status: "running",
        ports: [{ service: "web", host: "18084", container: "80", protocol: "tcp", bind_address: "0.0.0.0" }],
        publish: { host: "0.0.0.0", port: 80, path: "/dash" },
      });
      mock({
        "GET /api/agents": { body: [agent("local", "Hub", "hub"), agent("n2", "Node two"), agent("n3", "Node three")] },
        "GET /api/apps": { body: overview({ runtime: ready(), apps: [localApp, stoppedApp, noPortApp] }) },
        "GET /api/apps?node=n2": { body: overview({ runtime: ready(), apps: [remoteLoopback, remoteNoAddr] }) },
        "GET /api/apps?node=n3": { body: overview({ runtime: ready(), address: "203.0.113.5", apps: [remoteOk] } as Partial<AppsOverview>) },
      });
      renderPanel();
      const openBtn = await screen.findByRole("button", { name: "Open: Ok App" });
      expect(openBtn).toBeEnabled();
      await userEvent.click(openBtn);
      expect(openSpy).toHaveBeenCalledWith("http://localhost:18080/ui", "_blank", "noopener,noreferrer");

      const stoppedBtn = screen.getByRole("button", { name: "Open: Stopped App" });
      expect(stoppedBtn).toBeDisabled();
      expect(stoppedBtn).toHaveAttribute("title", "Start the app before opening it.");

      const noPortBtn = screen.getByRole("button", { name: "Open: No Port App" });
      expect(noPortBtn).toBeDisabled();
      expect(noPortBtn).toHaveAttribute("title", "No published host port matches the web port.");

      await userEvent.selectOptions(screen.getByRole("combobox"), "Node two");
      const loopBtn = await screen.findByRole("button", { name: "Open: Loop App" });
      expect(loopBtn).toBeDisabled();
      expect(loopBtn).toHaveAttribute("title", "Bound to localhost only on that server.");

      const noAddrBtn = screen.getByRole("button", { name: "Open: No Addr" });
      expect(noAddrBtn).toBeDisabled();
      expect(noAddrBtn).toHaveAttribute("title", "The server's address is not known.");

      await userEvent.selectOptions(screen.getByRole("combobox"), "Node three");
      const remOpenBtn = await screen.findByRole("button", { name: "Open: Remote Ok" });
      expect(remOpenBtn).toBeEnabled();
      await userEvent.click(remOpenBtn);
      expect(openSpy).toHaveBeenCalledWith("http://203.0.113.5:18084/dash", "_blank", "noopener,noreferrer");
    } finally {
      openSpy.mockRestore();
    }
  });

  it("toggles the per-app update confirmation policy only on Store apps (#845)", async () => {
    let confirm = true;
    let source: "catalog" | "override" = "catalog";
    const fn = mock({
      "GET /api/apps": () => ({
        body: overview({
          runtime: ready(),
          apps: [
            app({ id: "whoami", custom: true }),
            app({
              id: "ntfy",
              title: "ntfy",
              custom: false,
              version: "0.1.0",
              update_available: "0.2.0",
              update_confirm: confirm,
              update_confirm_source: source,
            }),
          ],
        }),
      }),
      "PUT /api/apps/ntfy/update-policy": () => {
        confirm = false;
        source = "override";
        return { body: { id: "ntfy", node: "", update_confirm: false, update_confirm_source: "override" } };
      },
    });
    renderPanel();
    const sw = await screen.findByRole("switch", { name: "Ask confirmation before updating ntfy" });
    expect(sw).toBeChecked();
    expect(screen.getByText("Confirmation required")).toBeInTheDocument();
    expect(screen.getByText(/From the Store catalog default/)).toBeInTheDocument();
    expect(screen.queryByRole("switch", { name: /whoami/ })).not.toBeInTheDocument();

    await userEvent.click(sw);
    await waitFor(() => expect(calls(fn)).toContain("PUT /api/apps/ntfy/update-policy"));
    expect(await screen.findByRole("switch", { name: "Ask confirmation before updating ntfy" })).not.toBeChecked();
    expect(screen.getByText(/Saved for this app/)).toBeInTheDocument();
  });

  it("updates a Store app from AppsPanel with confirmation dialog and shows digest notices (#805)", async () => {
    let ver = "0.1.0";
    let avail: string | undefined = "0.2.0";
    const fn = mock({
      "GET /api/apps": () => ({
        body: overview({
          runtime: ready(),
          apps: [
            app({
              id: "ntfy",
              title: "ntfy",
              custom: false,
              version: ver,
              update_available: avail,
              update_images: ["binwiederhier/ntfy@sha256:newdigest"],
              update_permissions: ["network.lan"],
            }),
            app({
              id: "digestapp",
              title: "Digest App",
              custom: false,
              version: "1.0.0",
              update_digest_notice: true,
            }),
          ],
        }),
      }),
      "POST /api/store/apps/ntfy/update": () => {
        ver = "0.2.0";
        avail = undefined;
        return { body: { op: "app.update", app: "ntfy" } };
      },
    });
    renderPanel();
    expect(await screen.findByText("A newer image digest is offered for 1.0.0.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Update: ntfy" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("Update ntfy?")).toBeInTheDocument();
    expect(within(dialog).getByText(/0\.1\.0 to 0\.2\.0/)).toBeInTheDocument();
    expect(within(dialog).getByText("binwiederhier/ntfy@sha256:newdigest")).toBeInTheDocument();
    expect(within(dialog).getByText("network.lan")).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole("button", { name: "Update" }));
    expect(await screen.findByRole("status")).toHaveTextContent("ntfy updated to 0.2.0.");
    const post = fn.mock.calls.find(([u]) => String(u) === "/api/store/apps/ntfy/update");
    expect(JSON.parse(String((post?.[1] as RequestInit).body))).toEqual({ version: "0.2.0" });
  });

  it("opens AppSettingsDialog from the card Settings button and saves settings (#897)", async () => {
    const fn = mock({
      "GET /api/apps": {
        body: overview({
          runtime: ready(),
          apps: [app({ id: "ntfy", title: "ntfy", custom: false, version: "0.1.0" })],
        }),
      },
      "GET /api/apps/ntfy/settings": {
        body: {
          id: "ntfy",
          kind: "store",
          fields: [
            { id: "base_url", label_en: "Public address", label_it: "Indirizzo pubblico", type: "text", value: "", requires_recreate: true },
          ],
        },
      },
      "PUT /api/apps/ntfy/settings": {
        body: { id: "ntfy", recreate_needed: true, changed_fields: ["base_url"] },
      },
    });
    renderPanel();
    await userEvent.click(await screen.findByRole("button", { name: "Settings: ntfy" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("ntfy settings")).toBeInTheDocument();
    const input = within(dialog).getByLabelText("Public address");
    await userEvent.type(input, "https://ntfy.example.org");
    await userEvent.click(within(dialog).getByRole("button", { name: "Save settings" }));
    await waitFor(() => expect(calls(fn)).toContain("PUT /api/apps/ntfy/settings"));
    expect(await screen.findByRole("status")).toHaveTextContent("Settings updated.");
  });

  it("offers non-destructive Reinstall when reinstall_needed is set, or instructs manual reinstall (#1431)", async () => {
    let needed = true;
    const fn = mock({
      "GET /api/apps": () => ({
        body: overview({
          runtime: ready(),
          apps: [
            app({
              id: "ntfy",
              title: "ntfy",
              custom: false,
              version: "0.1.0",
              publish: { host: "ntfy", port: 2586, path: "/" },
              reinstall_needed: needed,
              reinstall_available: true,
            }),
            app({
              id: "oldstore",
              title: "Old Store",
              custom: false,
              version: "0.1.0",
              reinstall_needed: true,
              reinstall_available: false,
            }),
          ],
        }),
      }),
      "POST /api/store/apps/ntfy/update": () => {
        needed = false;
        return { body: { op: "app.update", app: "ntfy" } };
      },
    });
    renderPanel();
    expect(await screen.findByText(/Reinstall to unlock them without losing data/)).toBeInTheDocument();
    expect(screen.getByText(/automatic reinstall is not available from the store/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Reinstall: Old Store" })).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "Reinstall: ntfy" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("Reinstall ntfy?")).toBeInTheDocument();
    expect(within(dialog).getByText(/Named volumes and app data are preserved/)).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole("button", { name: "Reinstall" }));
    expect(await screen.findByRole("status")).toHaveTextContent("ntfy reinstalled.");
    const post = fn.mock.calls.find(([u]) => String(u) === "/api/store/apps/ntfy/update");
    expect(JSON.parse(String((post?.[1] as RequestInit).body))).toEqual({ version: "0.1.0", reinstall: true });
  });
});
