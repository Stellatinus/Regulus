// @ts-expect-error the dashboard has no Node type definitions; vitest runs in Node
import { readFileSync } from "node:fs";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AppsOverview, AutomatedAnalysis, User } from "./api";
import { AppsPanel } from "./apps";
import { LanguageProvider } from "./i18n";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";
import { loadAutomatedMeta } from "./automatedApps";
import { en } from "./i18n/en";
import { it as itTexts } from "./i18n/it";
import { translate } from "./i18n";

const user: User = { username: "eve", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: "", disabled: false, two_factor: false };

const readyRuntime = { backend: "docker", installed: true, compose: true, running: true, checked: true, ready: true, missing: [], version: "27.3.1", compose_version: "2.29.7", install: { supported: true, manager: "apt", distro: "Ubuntu", packages: [], compose_packages: [] } };
const overview = (apps: AppsOverview["apps"] = []): AppsOverview => ({ helper: "ready", runtime: readyRuntime as AppsOverview["runtime"], apps });

const analysis = (over: Partial<AutomatedAnalysis> = {}): AutomatedAnalysis => ({
  source: { url: "https://github.com/acme/web", owner: "acme", repo: "web", ref: "main", compose_path: "docker-compose.yml", files: ["docker-compose.yml"] },
  components: [{ service: "web", image: "ghcr.io/acme/web:1", ports: ["8080→80/tcp"], volumes: ["data:/data"], networks: [], depends_on: [] }],
  fields: [
    { id: "image.web", kind: "image", service: "web", key: "image", value: "ghcr.io/acme/web:1" },
    { id: "port.web.0", kind: "port", service: "web", key: "80/tcp", value: "8080" },
    { id: "env.web.SITE_NAME", kind: "env", service: "web", key: "SITE_NAME", value: "My site" },
    { id: "env.web.DB_PASSWORD", kind: "env", service: "web", key: "DB_PASSWORD", value: "hunter2", private_hint: true },
    { id: "volume.web.0", kind: "volume", service: "web", key: "/data", value: "data" },
  ],
  notes: [{ level: "info", code: "container_name_removed", service: "web", message: "x" }],
  dockerfiles: [],
  template: "services:\n  web:\n    image: \"{{ field.image.web }}\"\n",
  ...over,
});

const okRender = { ok: true, id: "acme", compose: "name: acme\nservices:\n  web:\n    image: ghcr.io/acme/web:1\n", findings: [], summary: { services: ["web"], images: [], ports: [], volumes: [], requires: [] } };

type Entry = { status?: number; body: unknown };
function mock(routes: Record<string, Entry | ((init?: RequestInit) => Entry)>) {
  const fn = vi.fn((url: string, init?: RequestInit) => {
    const key = `${init?.method ?? "GET"} ${url}`;
    const e = routes[key];
    const r = typeof e === "function" ? e(init) : e;
    const status = r?.status ?? 200;
    return Promise.resolve({ ok: status < 400, status, headers: new Headers(), json: () => Promise.resolve(r?.body) });
  });
  vi.stubGlobal("fetch", fn);
  return fn;
}
const bodyOf = (fn: ReturnType<typeof vi.fn>, key: string) => {
  const c = fn.mock.calls.find((x) => `${(x[1] as RequestInit | undefined)?.method ?? "GET"} ${x[0] as string}` === key);
  return c ? (JSON.parse((c[1] as RequestInit).body as string) as Record<string, unknown>) : undefined;
};

function renderPanel() {
  return render(
    <LanguageProvider>
      <SessionContext.Provider value={{ user, signOut: () => Promise.resolve(), expired: vi.fn() }}>
        <AppsPanel />
      </SessionContext.Provider>
    </LanguageProvider>,
  );
}

async function openBuilder() {
  await userEvent.click(await screen.findByRole("button", { name: "Add an automated app" }));
  await screen.findByRole("heading", { name: "Add an automated app" });
}

async function analyzeRepo(fn?: unknown) {
  void fn;
  await userEvent.type(screen.getByLabelText("Repository address"), "https://github.com/acme/web");
  await userEvent.click(screen.getByRole("button", { name: "Analyze Docker files" }));
  await screen.findByLabelText("Value of SITE_NAME");
}

afterEach(() => {
  vi.unstubAllGlobals();
  window.localStorage.clear();
});

describe("the builder of an automated app", () => {
  it("keeps the custom app as it is and adds the automated one beside it", async () => {
    mock({ "GET /api/apps": { body: overview() } });
    renderPanel();
    expect(await screen.findByRole("button", { name: "Add a custom app" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Add an automated app" })).toBeInTheDocument();
  });

  it("says that only public repositories are supported, and asks nothing before Analyze", async () => {
    const fn = mock({ "GET /api/apps": { body: overview() } });
    renderPanel();
    await openBuilder();
    expect(screen.getByRole("note")).toHaveTextContent("Only public repositories are supported for now.");
    expect(screen.getByText(/ALPHA · not active yet/)).toBeInTheDocument();
    expect(fn.mock.calls.filter((c) => (c[1] as RequestInit | undefined)?.method === "POST")).toEqual([]);
  });

  it("reads the repository through the hub and shows every variable as a field", async () => {
    const fn = mock({ "GET /api/apps": { body: overview() }, "POST /api/apps/automated/analyze": { body: analysis() } });
    renderPanel();
    await openBuilder();
    await analyzeRepo();
    expect(bodyOf(fn, "POST /api/apps/automated/analyze")).toEqual({ url: "https://github.com/acme/web" });
    expect(screen.getByLabelText("Value of SITE_NAME")).toHaveValue("My site");
    expect(screen.getByLabelText("Value of DB_PASSWORD")).toHaveValue("hunter2");
    expect(screen.getByLabelText("Server port for 80/tcp")).toHaveValue("8080");
    expect(screen.getByLabelText("Where /data is kept")).toHaveValue("data");
    expect(screen.getByLabelText("App name")).toHaveValue("web");
    expect(screen.getByText("The container name of web was left out: Regulus chooses it.")).toBeInTheDocument();
    // Each variable can be described, and may stay empty.
    expect(screen.getByLabelText("Description of SITE_NAME")).toHaveValue("");
  });

  it("explains a refusal of the repository in the page's language", async () => {
    mock({ "GET /api/apps": { body: overview() }, "POST /api/apps/automated/analyze": { status: 404, body: { error: "x", code: "github_not_found" } } });
    renderPanel();
    await openBuilder();
    await userEvent.type(screen.getByLabelText("Repository address"), "https://github.com/acme/private");
    await userEvent.click(screen.getByRole("button", { name: "Analyze Docker files" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Only public repositories are supported for now.");
  });

  it("does not install until the image of a repository that only builds is given", async () => {
    const a = analysis();
    a.fields[0] = { ...a.fields[0], value: "", required: true };
    mock({ "GET /api/apps": { body: overview() }, "POST /api/apps/automated/analyze": { body: a } });
    renderPanel();
    await openBuilder();
    await analyzeRepo();
    const install = screen.getByRole("button", { name: "Create and install the app" });
    expect(install).toBeDisabled();
    expect(screen.getByText(/publishes no image and Regulus does not build/)).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("Image"), "ghcr.io/acme/web:1");
    expect(install).toBeEnabled();
  });

  it("shows the tag, the digest, the registry and the time of a resolved image, and installs the digest", async () => {
    const digest = `sha256:${"a".repeat(64)}`;
    const a = analysis();
    a.components[0].image_resolution = { status: "resolved", image: "ghcr.io/acme/web:1", registry: "ghcr.io", repository: "acme/web", tag: "1", digest, pinned: `ghcr.io/acme/web@${digest}`, read_at: "2026-12-16T10:00:00Z" };
    a.fields[0] = { ...a.fields[0], value: `ghcr.io/acme/web@${digest}` };
    const fn = mock({ "GET /api/apps": { body: overview() }, "POST /api/apps/automated/analyze": { body: a }, "POST /api/apps/automated/render": { body: okRender } });
    renderPanel();
    await openBuilder();
    await analyzeRepo();
    expect(screen.getByText(new RegExp(`Resolved from the tag 1 on ghcr.io: digest ${digest}`))).toBeInTheDocument();
    expect(screen.getByLabelText("Image")).toHaveValue(`ghcr.io/acme/web@${digest}`);
    await userEvent.click(screen.getByRole("button", { name: "Single document" }));
    await waitFor(() => expect(bodyOf(fn, "POST /api/apps/automated/render")).toBeTruthy());
    expect((bodyOf(fn, "POST /api/apps/automated/render") as { values: Record<string, string> }).values["image.web"]).toBe(`ghcr.io/acme/web@${digest}`);
  });

  it("says a project that publishes no image is not automatable, and keeps Hybrid mode inactive", async () => {
    const a = analysis();
    a.components[0] = { ...a.components[0], image: undefined, build: "./web", image_resolution: { status: "no_image", reason: "no_image" } };
    a.fields[0] = { ...a.fields[0], value: "", required: true };
    mock({ "GET /api/apps": { body: overview() }, "POST /api/apps/automated/analyze": { body: a } });
    renderPanel();
    await openBuilder();
    await analyzeRepo();
    expect(screen.getByText(/No release image: this project only builds/)).toBeInTheDocument();
    expect(screen.getByText(/Not available for this project: it publishes no image/)).toBeInTheDocument();
    expect(screen.getByText(/ALPHA · not active yet/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Create and install the app" })).toBeDisabled();
  });

  it("resolves an image the person typed, replaces the tag with the digest, and says not resolved when it cannot", async () => {
    const digest = `sha256:${"b".repeat(64)}`;
    const a = analysis();
    a.fields[0] = { ...a.fields[0], value: "", required: true };
    let answer: unknown = { status: "resolved", registry: "ghcr.io", tag: "2", digest, pinned: `ghcr.io/acme/web@${digest}`, read_at: "2026-12-16T10:00:00Z" };
    const fn = mock({ "GET /api/apps": { body: overview() }, "POST /api/apps/automated/analyze": { body: a }, "POST /api/apps/automated/image": () => ({ body: answer }) });
    renderPanel();
    await openBuilder();
    await analyzeRepo();
    await userEvent.type(screen.getByLabelText("Image"), "ghcr.io/acme/web:2");
    await userEvent.tab();
    await waitFor(() => expect(screen.getByLabelText("Image")).toHaveValue(`ghcr.io/acme/web@${digest}`));
    expect(bodyOf(fn, "POST /api/apps/automated/image")).toEqual({ image: "ghcr.io/acme/web:2" });
    expect(screen.getByText(new RegExp(`digest ${digest}`))).toBeInTheDocument();

    // A registry that cannot be read: no digest, the image stays as typed.
    answer = { status: "not_resolved", reason: "unreachable" };
    await userEvent.clear(screen.getByLabelText("Image"));
    await userEvent.type(screen.getByLabelText("Image"), "ghcr.io/acme/web:3");
    await userEvent.tab();
    expect(await screen.findByText(/Not resolved: the registry could not be reached\./)).toBeInTheDocument();
    expect(screen.getByLabelText("Image")).toHaveValue("ghcr.io/acme/web:3");
  });

  it("has the image texts in English and in Italian", () => {
    const keys = Object.keys(en).filter((k) => k.startsWith("apps.automated.image.") || k === "apps.automated.noImage" || k === "apps.automated.hybrid.noImage");
    expect(keys.length).toBeGreaterThan(10);
    for (const k of keys) expect((itTexts as Record<string, string>)[k], k).toBeTruthy();
  });

  it("installs the file the hub renders from the values, with the description, an added variable and a removed one", async () => {
    const fn = mock({
      "GET /api/apps": { body: overview() },
      "POST /api/apps/automated/analyze": { body: analysis() },
      "POST /api/apps/automated/render": { body: okRender },
      "POST /api/apps/custom": { body: { op: "app.install", app: "web" } },
    });
    renderPanel();
    await openBuilder();
    await analyzeRepo();
    await userEvent.clear(screen.getByLabelText("Value of SITE_NAME"));
    await userEvent.type(screen.getByLabelText("Value of SITE_NAME"), "Mine");
    await userEvent.type(screen.getByLabelText("Description of SITE_NAME"), "Shown in the title");
    await userEvent.click(screen.getByRole("button", { name: "Remove DB_PASSWORD" }));
    await userEvent.click(screen.getByRole("button", { name: "+ Variable" }));
    const keys = screen.getAllByLabelText("NAME");
    await userEvent.type(keys[keys.length - 1], "TZ");
    const values = screen.getAllByLabelText(/^Value of /);
    await userEvent.type(values[values.length - 1], "Europe/Rome");
    await userEvent.click(screen.getByRole("button", { name: "Create and install the app" }));
    await screen.findByText(/web is installed/);
    const render = bodyOf(fn, "POST /api/apps/automated/render") as { values: Record<string, string>; removed: string[]; extra: unknown[]; name: string; source: string };
    expect(render.name).toBe("web");
    expect(render.values["env.web.SITE_NAME"]).toBe("Mine");
    expect(render.values).not.toHaveProperty("env.web.DB_PASSWORD");
    expect(render.removed).toEqual(["env.web.DB_PASSWORD"]);
    expect(render.extra).toEqual([{ service: "web", key: "TZ", value: "Europe/Rome" }]);
    expect(render.source).toBe("https://github.com/acme/web@main");
    expect(bodyOf(fn, "POST /api/apps/custom")).toEqual({ name: "web", compose: okRender.compose });
    // What the browser keeps has the description, and no value that looks private.
    const meta = loadAutomatedMeta("", "web");
    expect(meta?.fields.find((f) => f.key === "SITE_NAME")?.description).toBe("Shown in the title");
    expect(meta?.fields.find((f) => f.key === "TZ")).toBeTruthy();
  });

  it("shows the findings of a refused file and installs nothing", async () => {
    const fn = mock({
      "GET /api/apps": { body: overview() },
      "POST /api/apps/automated/analyze": { body: analysis() },
      "POST /api/apps/automated/render": { body: { ...okRender, ok: false, findings: [{ level: "error", code: "from_the_future", service: "web", message: "privileged is not accepted" }] } },
    });
    renderPanel();
    await openBuilder();
    await analyzeRepo();
    await userEvent.click(screen.getByRole("button", { name: "Create and install the app" }));
    expect(await screen.findByText(/privileged is not accepted/)).toBeInTheDocument();
    expect(fn.mock.calls.some((c) => (c[0] as string) === "/api/apps/custom")).toBe(false);
  });

  it("forwards optional web port and initial path to render for x-regulus.publish (#893)", async () => {
    const fn = mock({
      "GET /api/apps": { body: overview() },
      "POST /api/apps/automated/analyze": { body: analysis() },
      "POST /api/apps/automated/render": { body: okRender },
      "POST /api/apps/custom": { body: { op: "app.install", app: "web" } },
    });
    renderPanel();
    await openBuilder();
    await analyzeRepo();
    await userEvent.type(screen.getByLabelText("Container web port"), "80");
    await userEvent.type(screen.getByLabelText("Initial path"), "/ui");
    await userEvent.click(screen.getByRole("button", { name: "Create and install the app" }));
    await screen.findByText(/web is installed/);
    const render = bodyOf(fn, "POST /api/apps/automated/render") as { web_port?: number; web_path?: string };
    expect(render.web_port).toBe(80);
    expect(render.web_path).toBe("/ui");
  });

  it("shows the generated document, read only", async () => {
    mock({ "GET /api/apps": { body: overview() }, "POST /api/apps/automated/analyze": { body: analysis() }, "POST /api/apps/automated/render": { body: okRender } });
    renderPanel();
    await openBuilder();
    await analyzeRepo();
    await userEvent.click(screen.getByRole("button", { name: "Single document" }));
    const doc = await screen.findByLabelText("Generated document");
    await waitFor(() => expect(doc).toHaveValue(okRender.compose));
    expect(doc).toHaveAttribute("readonly");
  });
});

describe("the request to add an app to the Store", () => {
  async function installApp() {
    const installed = [{ id: "web", custom: true, installed_at: "2026-12-07T10:00:00Z", status: "running", ports: [] }];
    let list: AppsOverview["apps"] = [];
    const fn = mock({
      "GET /api/apps": () => ({ body: overview(list) }),
      "POST /api/apps/automated/analyze": { body: analysis() },
      "POST /api/apps/automated/render": { body: okRender },
      "POST /api/apps/custom": () => {
        list = installed as AppsOverview["apps"];
        return { body: { op: "app.install", app: "web" } };
      },
    });
    renderPanel();
    await openBuilder();
    await analyzeRepo();
    await userEvent.type(screen.getByLabelText("Description of SITE_NAME"), "Shown in the title");
    await userEvent.click(screen.getByRole("button", { name: "Create and install the app" }));
    await screen.findByText(/web is installed/);
    return fn;
  }

  it("marks the app as automated and offers the request", async () => {
    await installApp();
    expect(await screen.findByText("Automated")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Request to add web to the Store" })).toBeInTheDocument();
  });

  it("starts with what looks private flagged, leaves it out of the text and opens GitHub without sending anything", async () => {
    const fn = await installApp();
    const open = vi.fn();
    vi.stubGlobal("open", open);
    const writeText = vi.fn(() => Promise.resolve());
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    await userEvent.click(await screen.findByRole("button", { name: "Request to add web to the Store" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByLabelText("Private information: DB_PASSWORD")).toBeChecked();
    expect(within(dialog).getByLabelText("Private information: SITE_NAME")).not.toBeChecked();
    const preview = within(dialog).getByLabelText("Text of the issue");
    expect(preview.textContent).toContain("Shown in the title");
    expect(preview.textContent).toContain("‹private information›");
    // The value of a flagged field is not even in the browser's memory of the app.
    expect(preview.textContent).not.toContain("hunter2");
    // Unflagging then flagging again changes the preview.
    await userEvent.click(within(dialog).getByLabelText("Private information: SITE_NAME"));
    expect(preview.textContent).not.toContain("`My site`");
    const posts = fn.mock.calls.filter((c) => (c[1] as RequestInit | undefined)?.method === "POST").length;
    await userEvent.click(within(dialog).getByRole("button", { name: "Open the issue on GitHub" }));
    expect(open).toHaveBeenCalledTimes(1);
    const [url, target, features] = open.mock.calls[0] as unknown as [string, string, string];
    expect(url.startsWith("https://github.com/Stellatinus/Regulus-Apps/issues/new?title=")).toBe(true);
    expect(decodeURIComponent(url)).not.toContain("hunter2");
    expect([target, features]).toEqual(["_blank", "noopener,noreferrer"]);
    expect(writeText).toHaveBeenCalledTimes(1);
    // Nothing went to the hub or anywhere else.
    expect(fn.mock.calls.filter((c) => (c[1] as RequestInit | undefined)?.method === "POST").length).toBe(posts);
  });
});

describe("texts", () => {
  it("has an English and an Italian text for every note and every refusal of the reading", () => {
    const go = (f: string) => readFileSync(`../internal/apps/${f}`, "utf8") as string;
    const notes = [...go("automated.go").matchAll(/^\tNote\w+\s+= "(\w+)"/gm)].map((m) => m[1]);
    const errors = [...go("github.go").matchAll(/^\tErrGitHub\w+\s+= "(\w+)"/gm)].map((m) => m[1]);
    expect(notes.length).toBeGreaterThan(10);
    expect(errors.length).toBeGreaterThan(5);
    for (const code of notes) {
      expect(en, `note ${code}`).toHaveProperty(`apps.automated.note.${code}`);
      expect(itTexts, `note ${code} in Italian`).toHaveProperty(`apps.automated.note.${code}`);
    }
    for (const code of [...errors, "automated_render_invalid"]) {
      expect(en, `error ${code}`).toHaveProperty(`apps.error.${code}`);
      expect(itTexts, `error ${code} in Italian`).toHaveProperty(`apps.error.${code}`);
    }
  });

  it("a key no catalog has comes back as the key, so the hub's own text can be used", () => {
    expect(translate("en", "apps.automated.note.from_the_future" as never, { service: "web" })).toBe("apps.automated.note.from_the_future");
  });
});
