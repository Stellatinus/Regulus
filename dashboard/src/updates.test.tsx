import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { RolloutStatus, UpdateStatus, User } from "./api";
import { SessionContext } from "./session";
import { ADMIN_PERMISSIONS } from "./test-users";
import { UpdatesPage } from "./updates";
import { InstallTab } from "./settings/InstallTab";

const now = new Date().toISOString();
const admin: User = {
  username: "admin",
  role: "admin",
  permissions: ADMIN_PERMISSIONS,
  created_at: now,
  disabled: false,
  two_factor: false,
};

const base: UpdateStatus = {
  current_version: "0.1.0",
  release_build: true,
  checks_enabled: true,
  mode: "manual",
  channel: "stable",
  platform: "linux/amd64",
  checked_at: now,
  checking: false,
  latest: null,
  update_available: false,
  staged: null,
  downloading: false,
  apply_enabled: false,
  apply_available: false,
  applying: false,
  last_apply: null,
};

const newer: UpdateStatus = {
  ...base,
  latest: {
    version: "0.2.0",
    tag: "v0.2.0",
    prerelease: false,
    channel: "stable",
    url: "https://github.com/Stellatinus/Regulus/releases/tag/v0.2.0",
    notes: "Adds updates.",
    published_at: now,
  },
  update_available: true,
};

const staged: UpdateStatus = {
  ...newer,
  staged: {
    version: "0.2.0",
    tag: "v0.2.0",
    archive: "regulus_0.2.0_linux_amd64.tar.gz",
    sha256: "ab".repeat(32),
    size: 12 * 1024 * 1024,
    verified: "checksum",
    staged_at: now,
    signed: true,
  },
};

const idle: RolloutStatus = {
  target: "0.2.0",
  state: "idle",
  candidates: [],
  agents: [],
  started_at: null,
  finished_at: null,
};
const web1 = { id: "agent-1", hostname: "web1", from: "0.1.0" } as const;
const web2 = { id: "agent-2", hostname: "web2", from: "0.1.0" } as const;

interface Call {
  method: string;
  path: string;
  body: unknown;
}

// mockHub answers each request with the next response queued for "METHOD path"
// (the last one repeats).
function mockHub(
  given: Record<string, { status?: number; data: unknown }[]>,
): Call[] {
  const responses: Record<string, { status?: number; data: unknown }[]> = {
    "GET /api/updates/rollout": [{ data: idle }],
    ...given,
  };
  const calls: Call[] = [];
  const index: Record<string, number> = {};
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, init?: RequestInit) => {
      const method = init?.method ?? "GET";
      const key = `${method} ${path}`;
      calls.push({
        method,
        path,
        body: init?.body
          ? (JSON.parse(init.body as string) as unknown)
          : undefined,
      });
      const queue = responses[key] ?? [
        { status: 404, data: { error: "not found" } },
      ];
      const i = Math.min(index[key] ?? 0, queue.length - 1);
      index[key] = (index[key] ?? 0) + 1;
      const { status = 200, data } = queue[i];
      return Promise.resolve({
        ok: status < 400,
        status,
        json: () => Promise.resolve(data),
      });
    }),
  );
  return calls;
}

function renderPage(page: "updates" | "install" = "updates") {
  return render(
    <SessionContext.Provider
      value={{
        user: admin,
        signOut: () => Promise.resolve(),
        expired: vi.fn(),
      }}
    >
      {page === "install" ? <InstallTab /> : <UpdatesPage />}
    </SessionContext.Provider>,
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

describe("UpdatesPage", () => {
  it("says Regulus is up to date", async () => {
    mockHub({
      "GET /api/updates": [
        { data: { ...base, latest: { ...newer.latest!, version: "0.1.0" } } },
      ],
    });
    renderPage();
    expect(
      await screen.findByText(
        /Regulus is up to date: the newest stable release is 0.1.0/,
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByText("0.1.0", { selector: "strong" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /^Download/ }),
    ).not.toBeInTheDocument();
  });

  it("says what a rollback does not restore on a PostgreSQL hub", async () => {
    mockHub({ "GET /api/updates": [{ data: { ...base, postgres: true } }] });
    renderPage();
    expect(
      await screen.findByTestId("updates-postgres-note"),
    ).toHaveTextContent(/puts back the program only, not the database/);
  });

  it("shows no PostgreSQL note on a SQLite hub", async () => {
    mockHub({ "GET /api/updates": [{ data: base }] });
    renderPage();
    await screen.findAllByText(/release/i);
    expect(screen.queryByTestId("updates-postgres-note")).toBeNull();
  });

  it("warns when the hub has not reached the release server for days", async () => {
    const old = new Date(Date.now() - 5 * 24 * 3600 * 1000).toISOString();
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...base,
            check_error: "cannot reach the release server",
            succeeded_at: old,
            check_stale: true,
          },
        },
      ],
    });
    renderPage();
    expect(
      await screen.findByText(
        /has not been able to ask for new releases since/,
      ),
    ).toBeInTheDocument();
  });

  it("warns when the hub has never reached the release server", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...base,
            check_error: "boom",
            succeeded_at: null,
            check_stale: true,
          },
        },
      ],
    });
    renderPage();
    expect(
      await screen.findByText(/has never been able to ask for new releases/),
    ).toBeInTheDocument();
  });

  // #263: a stale, replayed or incomplete signed release index warns.
  it.each([
    [
      "expired",
      "2026-10-01T00:00:00Z",
      /signed list of releases that this hub last verified expired/,
    ],
    [
      "replayed",
      "2026-09-01T00:00:00Z",
      /older than one this hub already verified/,
    ],
    [
      "hidden",
      "0.3.0",
      /names version 0\.3\.0, but the release server does not list it/,
    ],
    ["missing", undefined, /no longer offers the signed list/],
    ["invalid", "bad signature", /could not be verified: bad signature/],
  ] as const)(
    "warns about the release index: %s",
    async (problem, detail, text) => {
      mockHub({
        "GET /api/updates": [
          {
            data: {
              ...base,
              succeeded_at: now,
              index_problem: problem,
              index_detail: detail,
            },
          },
        ],
      });
      renderPage();
      expect(await screen.findByText(text)).toBeInTheDocument();
    },
  );

  it("does not warn when the release index is fine", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...base,
            succeeded_at: now,
            index: { tag: "v0.4.0", issued_at: now, expires: now },
          },
        },
      ],
    });
    renderPage();
    await screen.findByText(/Checked/);
    expect(
      screen.queryByText(/signed list of releases/),
    ).not.toBeInTheDocument();
  });

  it("does not warn after a recent successful check", async () => {
    mockHub({ "GET /api/updates": [{ data: { ...base, succeeded_at: now } }] });
    renderPage();
    await screen.findByText(/Checked/);
    expect(screen.queryByText(/ask for new releases/)).not.toBeInTheDocument();
  });

  it("offers a newer release with its notes and a link", async () => {
    mockHub({ "GET /api/updates": [{ data: newer }] });
    renderPage();
    const box = await screen.findByRole("status", { name: "Update available" });
    expect(within(box).getByText("Version 0.2.0")).toBeInTheDocument();
    expect(within(box).getByText("Adds updates.")).toBeInTheDocument();
    expect(
      within(box).getByRole("link", { name: "Release page" }),
    ).toHaveAttribute("href", newer.latest!.url);
    expect(
      screen.getByRole("button", { name: "Download 0.2.0" }),
    ).toBeEnabled();
  });

  it("names the channel of a pre-release", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...newer,
            channel: "alpha",
            latest: {
              ...newer.latest!,
              version: "0.3.0-alpha.1",
              tag: "v0.3.0-alpha.1",
              prerelease: true,
              channel: "alpha",
            },
          },
        },
      ],
    });
    renderPage();
    const box = await screen.findByRole("status", { name: "Update available" });
    expect(box).toHaveTextContent(
      "Version 0.3.0-alpha.1 (alpha) is available.",
    );
    expect(screen.getByRole("button", { name: /^Alpha/ })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
  });

  it("does not link a release page that is not https", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...newer,
            latest: { ...newer.latest!, url: "javascript:alert(1)" },
          },
        },
      ],
    });
    renderPage();
    await screen.findByRole("status", { name: "Update available" });
    expect(
      screen.queryByRole("link", { name: "Release page" }),
    ).not.toBeInTheDocument();
  });

  it("checks now and shows the answer", async () => {
    const calls = mockHub({
      "GET /api/updates": [{ data: base }],
      "POST /api/updates/check": [{ data: newer }],
    });
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Check now" }),
    );
    expect(
      await screen.findByRole("status", { name: "Update available" }),
    ).toBeInTheDocument();
    expect(calls).toContainEqual({
      method: "POST",
      path: "/api/updates/check",
      body: {},
    });
  });

  it("shows why a check failed, from the answer and from the status", async () => {
    mockHub({
      "GET /api/updates": [
        { data: base },
        {
          data: {
            ...base,
            check_error: "the release server's request limit is used up",
          },
        },
      ],
      "POST /api/updates/check": [
        {
          status: 502,
          data: { error: "the release server's request limit is used up" },
        },
      ],
    });
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Check now" }),
    );
    const alerts = await screen.findAllByRole("alert");
    expect(alerts.map((a) => a.textContent).join("\n")).toMatch(
      /request limit is used up/,
    );
    expect(
      await screen.findByText(/The last check failed/),
    ).toBeInTheDocument();
  });

  it("downloads, follows the progress and says it is not installed", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const calls = mockHub({
      "GET /api/updates": [
        { data: newer },
        { data: { ...newer, downloading: true } },
        { data: staged },
      ],
      "POST /api/updates/download": [
        { status: 202, data: { ...newer, downloading: true } },
      ],
    });
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Download 0.2.0" }),
    );
    expect(await screen.findByText("Downloading…")).toBeInTheDocument();
    // The hub is still downloading at the first poll and done at the second.
    await vi.advanceTimersByTimeAsync(2100);
    await vi.advanceTimersByTimeAsync(2100);
    const box = await screen.findByRole("status", {
      name: "Downloaded update",
    });
    expect(box).toHaveTextContent("12.0 MiB");
    expect(box).toHaveTextContent("not installed");
    expect(box).toHaveTextContent("was not set up to install updates itself");
    expect(
      screen.queryByRole("button", { name: /^Download/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /^Install/ }),
    ).not.toBeInTheDocument();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(1);
  });

  it("says when the signature of the download was checked", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...staged,
            staged: { ...staged.staged!, verified: "signature" },
          },
        },
      ],
    });
    renderPage();
    const box = await screen.findByRole("status", {
      name: "Downloaded update",
    });
    expect(box).toHaveTextContent("Its signature was checked");
    expect(box).not.toHaveTextContent("does not prove who published it");
  });

  it("shows a failed download", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...newer,
            download_error:
              "regulus_0.2.0_linux_amd64.tar.gz does not match its checksum",
          },
        },
      ],
    });
    renderPage();
    expect(
      await screen.findByText(
        /The download failed: .*does not match its checksum/,
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Download 0.2.0" }),
    ).toBeEnabled();
  });

  it("explains a development build and a hub with checks off", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...base,
            current_version: "dev",
            release_build: false,
            checks_enabled: false,
            checked_at: null,
          },
        },
      ],
    });
    renderPage();
    expect(await screen.findByText(/development build/)).toBeInTheDocument();
    expect(
      screen.getByText(/turned off in the configuration/),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Check now" })).toBeDisabled();
  });

  it("saves the mode and the channel", async () => {
    const calls = mockHub({
      "GET /api/updates": [{ data: base }],
      "PUT /api/updates/settings": [
        { data: { ...base, mode: "download", channel: "beta" } },
      ],
    });
    renderPage();
    const save = await screen.findByRole("button", { name: "Save" });
    expect(save).toBeDisabled();
    await userEvent.click(
      screen.getByRole("switch", { name: "Download updates automatically" }),
    );
    await userEvent.click(screen.getByRole("button", { name: /^Beta/ }));
    await userEvent.click(save);
    await waitFor(() =>
      expect(calls).toContainEqual({
        method: "PUT",
        path: "/api/updates/settings",
        body: { mode: "download", channel: "beta" },
      }),
    );
    // The form follows the saved state and has nothing left to save.
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Save" })).toBeDisabled(),
    );
    expect(
      screen.getByRole("switch", { name: "Download updates automatically" }),
    ).toBeChecked();
  });

  it("shows an error when the status cannot be loaded", async () => {
    mockHub({
      "GET /api/updates": [{ status: 500, data: { error: "internal error" } }],
    });
    renderPage();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "internal error",
    );
  });

  const ready: UpdateStatus = {
    ...staged,
    staged: { ...staged.staged!, verified: "signature" },
    apply_enabled: true,
    apply_available: true,
  };

  // #487: an update to a less stable level names both ends, says what it
  // means and how to go back up, and is installed only after an explicit yes
  // that is sent along; any other update sends {} as before.
  it("warns and asks for a confirmation before moving to a less stable level", async () => {
    const lower: UpdateStatus = {
      ...ready,
      mode: "automatic",
      window_start: "03:00",
      window_end: "05:00",
      channel: "alpha",
      lower_level: {
        from_version: "0.1.0",
        from_level: "stable",
        to_version: "0.2.0",
        to_level: "alpha",
      },
    };
    const calls = mockHub({
      "GET /api/updates": [{ data: lower }],
      "POST /api/updates/apply": [
        {
          status: 202,
          data: { ...lower, applying: true, apply_available: false },
        },
      ],
    });
    renderPage();
    const warning = await screen.findByRole("alert", {
      name: "Less stable level",
    });
    expect(warning).toHaveTextContent(
      "You are on stable 0.1.0 and this installs alpha 0.2.0, a less stable level.",
    );
    expect(warning).toHaveTextContent("may need a rollback");
    expect(warning).toHaveTextContent("set the channel to stable");
    expect(warning).toHaveTextContent("automatic mode never installs");

    await userEvent.click(
      await screen.findByRole("button", { name: "Install 0.2.0" }),
    );
    // One dialog: Confirm waits for the yes to the lower level (#693).
    const dialog = screen.getByRole("alertdialog", { name: "Install 0.2.0" });
    const install = within(dialog).getByRole("button", { name: "Confirm" });
    expect(install).toBeDisabled();
    await userEvent.click(
      within(dialog).getByRole("checkbox", { name: /moves this hub to alpha/ }),
    );
    await userEvent.click(install);
    await waitFor(() =>
      expect(calls).toContainEqual({
        method: "POST",
        path: "/api/updates/apply",
        body: { confirm_lower_level: true },
      }),
    );
  });

  // #254: units that an update from the dashboard left behind.
  it("tells the manual step when units differ from this version's", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...base,
            current_version: "0.2.0",
            host: {
              differ: ["regulus.service"],
              missing: ["regulus-update-recover.service"],
            },
          },
        },
      ],
    });
    renderPage("install");
    const note = await screen.findByRole("status", {
      name: "Units to refresh",
    });
    expect(note).toHaveTextContent("replaces only the program");
    expect(note).toHaveTextContent(
      "differ from the ones this version ships: regulus.service.",
    );
    expect(note).toHaveTextContent(
      "not installed: regulus-update-recover.service.",
    );
    expect(note).toHaveTextContent("sh install.sh --version 0.2.0");
  });

  const unit = (name: string, fixable = true) => ({
    id: `unit:${name}`,
    kind: "unit" as const,
    name,
    status: "missing" as const,
    fixable,
  });

  it("offers a Repair button for each missing item the hub can create", async () => {
    const calls = mockHub({
      "GET /api/updates": [
        {
          data: {
            ...base,
            current_version: "0.7.0-beta.1",
            host: {
              missing: ["regulus-apps.path", "regulus-apps.service"],
              items: [unit("regulus-apps.path"), unit("regulus-apps.service")],
            },
          },
        },
      ],
      "POST /api/updates/host/repair": [
        { status: 202, data: { ...base, host_repairing: true } },
      ],
    });
    renderPage("install");
    const note = await screen.findByRole("status", {
      name: "Units to refresh",
    });
    expect(note).toHaveTextContent("regulus-apps.path");
    // The apps helper is something the button creates: no installer needed.
    expect(note).not.toHaveTextContent("install.sh");
    expect(note).toHaveTextContent("take a backup");
    await userEvent.click(
      within(note).getByRole("button", { name: "Repair regulus-apps.path" }),
    );
    await waitFor(() =>
      expect(calls).toContainEqual(
        expect.objectContaining({
          method: "POST",
          path: "/api/updates/host/repair",
          body: { items: ["unit:regulus-apps.path"] },
        }),
      ),
    );
  });

  it("repairs everything at once", async () => {
    const calls = mockHub({
      "GET /api/updates": [
        {
          data: {
            ...base,
            host: {
              items: [unit("regulus-apps.path"), unit("regulus-power.path")],
            },
          },
        },
      ],
      "POST /api/updates/host/repair": [{ status: 202, data: base }],
    });
    renderPage("install");
    await userEvent.click(
      await screen.findByRole("button", { name: "Repair all" }),
    );
    await waitFor(() =>
      expect(calls).toContainEqual(
        expect.objectContaining({
          path: "/api/updates/host/repair",
          body: {
            items: ["unit:regulus-apps.path", "unit:regulus-power.path"],
          },
        }),
      ),
    );
  });

  it("does not offer Repair for what only the installer can put right", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...base,
            current_version: "0.2.0",
            host: {
              missing: ["regulus.service"],
              items: [unit("regulus.service", false)],
            },
          },
        },
      ],
    });
    renderPage("install");
    const note = await screen.findByRole("status", {
      name: "Units to refresh",
    });
    expect(within(note).queryByRole("button", { name: /Repair/ })).toBeNull();
    expect(note).toHaveTextContent("sh install.sh --version 0.2.0");
  });

  it("shows the result of a repair, and the manual way when it failed", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...base,
            host_repair: {
              state: "done",
              items: ["unit:regulus-apps.path"],
              changes: ["wrote /etc/systemd/system/regulus-apps.path"],
              at: "2026-12-06T10:00:00Z",
            },
          },
        },
      ],
    });
    const { unmount } = renderPage("install");
    const ok = await screen.findByRole("status", { name: "Units to refresh" });
    expect(ok).toHaveTextContent("The repair is done.");
    expect(ok).toHaveTextContent("wrote /etc/systemd/system/regulus-apps.path");
    unmount();

    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...base,
            host: { items: [unit("regulus-apps.path")] },
            host_repair: {
              state: "failed",
              items: ["unit:regulus-apps.path"],
              error: "systemctl enable: boom",
              at: "2026-12-06T10:00:00Z",
            },
          },
        },
      ],
    });
    renderPage("install");
    const bad = await screen.findByRole("status", { name: "Units to refresh" });
    expect(bad).toHaveTextContent("systemctl enable: boom");
    expect(bad).toHaveTextContent("sudo regulus host-sync");
    expect(bad).toHaveTextContent("take a backup");
  });

  it("shows nothing about units when there is nothing to refresh", async () => {
    mockHub({ "GET /api/updates": [{ data: base }] });
    renderPage();
    await screen.findByRole("region", { name: "Regulus Mesh on this hub" });
    expect(
      screen.queryByRole("status", { name: "Units to refresh" }),
    ).toBeNull();
  });

  it("says nothing about levels for an update that does not lower it", async () => {
    mockHub({ "GET /api/updates": [{ data: ready }] });
    renderPage();
    await screen.findByRole("button", { name: "Install 0.2.0" });
    expect(
      screen.queryByRole("alert", { name: "Less stable level" }),
    ).toBeNull();
  });

  // The servers: once for the group, with how many are on a higher level.
  it("asks once for the group before moving servers to a less stable level", async () => {
    const calls = mockHub({
      "GET /api/updates": [{ data: base }],
      "GET /api/updates/rollout": [
        {
          data: {
            ...idle,
            target: "0.2.0-alpha.1",
            target_level: "alpha",
            lowers_level: 2,
            candidates: [web1, web2],
          },
        },
      ],
      "POST /api/updates/rollout": [
        {
          status: 202,
          data: { ...idle, state: "running", agents: [web1, web2] },
        },
      ],
    });
    renderPage();
    const warning = await screen.findByRole("alert", {
      name: "Less stable level",
    });
    expect(warning).toHaveTextContent(
      "2 of the servers run a more stable level than alpha (0.1.0)",
    );
    await userEvent.click(screen.getByRole("button", { name: /Update 2 servers/ }));
    const dialog = screen.getByRole("alertdialog", { name: /Update the servers to/ });
    const confirm = within(dialog).getByRole("button", { name: "Confirm" });
    expect(confirm).toBeDisabled();
    await userEvent.click(
      within(dialog).getByRole("checkbox", {
        name: /Force the move to a less stable release \(0\.1\.0 → 0\.2\.0 alpha 1\)/,
      }),
    );
    await userEvent.click(confirm);
    await waitFor(() =>
      expect(calls).toContainEqual({
        method: "POST",
        path: "/api/updates/rollout",
        body: { wave_size: 1, confirm_lower_level: true },
      }),
    );
  });

  it("words the warning for one beta server and an alpha hub the way a person says it", async () => {
    const beta = {
      id: "agent-3",
      hostname: "ubuserve",
      from: "0.4.1-beta.4",
    } as const;
    mockHub({
      "GET /api/updates": [{ data: base }],
      "GET /api/updates/rollout": [
        {
          data: {
            ...idle,
            target: "0.5.0-alpha.1",
            target_level: "alpha",
            lowers_level: 1,
            candidates: [beta],
          },
        },
      ],
    });
    renderPage();
    const warning = await screen.findByRole("alert", {
      name: "Less stable level",
    });
    expect(warning).toHaveTextContent(
      "A server runs a more stable level than alpha (0.4.1 beta 4). Updating it to a less stable version is not recommended.",
    );
    expect(warning).toHaveTextContent(
      "You can still update by forcing the move to a less stable release.",
    );
    // The yes itself is in the dialog the button opens, with the levels link.
    await userEvent.click(screen.getByRole("button", { name: /Update this server/ }));
    const dialog = screen.getByRole("alertdialog");
    expect(
      within(dialog).getByRole("checkbox", {
        name: /Force the move to a less stable release \(0\.4\.1 beta 4 → 0\.5\.0 alpha 1\)/,
      }),
    ).toBeInTheDocument();
    expect(
      within(dialog).getByRole("link", { name: "What the levels mean" }),
    ).toHaveAttribute("href", expect.stringContaining("release-levels"));
  });

  it("installs after a confirmation and follows the restart", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const calls = mockHub({
      "GET /api/updates": [
        { data: ready },
        { data: { ...ready, applying: true, apply_available: false } },
        { status: 502, data: { error: "bad gateway" } },
        {
          data: {
            ...base,
            current_version: "0.2.0",
            apply_enabled: true,
            last_apply: {
              version: "0.2.0",
              from: "0.1.0",
              outcome: "applied",
              at: now,
            },
          },
        },
      ],
      "POST /api/updates/apply": [
        {
          status: 202,
          data: { ...ready, applying: true, apply_available: false },
        },
      ],
    });
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Install 0.2.0" }),
    );
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);
    const dialog = screen.getByRole("alertdialog", { name: "Install 0.2.0" });
    expect(dialog).toHaveTextContent("restarts");
    expect(dialog).toHaveTextContent("rollback");
    // The focus starts on Cancel: an update is not one stray Enter away.
    expect(within(dialog).getByRole("button", { name: "Cancel" })).toHaveFocus();
    await userEvent.click(within(dialog).getByRole("button", { name: "Confirm" }));
    expect(await screen.findByText(/Installing 0.2.0…/)).toBeInTheDocument();
    expect(calls).toContainEqual({
      method: "POST",
      path: "/api/updates/apply",
      body: {},
    });
    // The hub goes away for a moment and comes back with the new version.
    await vi.advanceTimersByTimeAsync(2100);
    await vi.advanceTimersByTimeAsync(2100);
    await vi.advanceTimersByTimeAsync(2100);
    expect(
      await screen.findByText(/Updated to 0.2.0 from 0.1.0/),
    ).toBeInTheDocument();
    expect(
      within(
        screen.getByRole("region", { name: "Regulus Mesh on this hub" }),
      ).getByText("0.2.0", { selector: "strong" }),
    ).toBeInTheDocument();
  });

  it("can be cancelled before anything is sent", async () => {
    const calls = mockHub({ "GET /api/updates": [{ data: ready }] });
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Install 0.2.0" }),
    );
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);
  });

  it("is cancelled by Escape and by a click outside, and nothing is started (#693)", async () => {
    const calls = mockHub({ "GET /api/updates": [{ data: ready }] });
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Install 0.2.0" }));
    expect(screen.getByRole("alertdialog")).toBeInTheDocument();
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Install 0.2.0" }));
    const backdrop = screen.getByRole("alertdialog").parentElement as HTMLElement;
    await userEvent.pointer({ keys: "[MouseLeft]", target: backdrop });
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);
  });

  it("asks nothing inline: no second confirmation under the Install button (#693)", async () => {
    mockHub({ "GET /api/updates": [{ data: ready }] });
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Install 0.2.0" }));
    expect(screen.queryByRole("group", { name: "Confirm installation" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Install now" })).not.toBeInTheDocument();
  });

  it("does not offer to install a release that was not verified by its signature", async () => {
    mockHub({
      "GET /api/updates": [{ data: { ...ready, apply_available: false } }],
    });
    renderPage();
    await screen.findByRole("status", { name: "Downloaded update" });
    expect(
      screen.queryByRole("button", { name: /^Install/ }),
    ).not.toBeInTheDocument();
  });

  // #378: a data_dir the installer's units do not watch turns Install off and
  // names the command, instead of a request that waits for nothing.
  it("turns Install off and says what to run when the installer does not watch the data directory", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...ready,
            apply_available: false,
            apply_blocked: "data_dir",
            host: {
              items: [
                {
                  id: "setting:data_dir",
                  kind: "setting",
                  name: "data_dir",
                  status: "missing",
                  fixable: false,
                },
              ],
            },
          },
        },
      ],
    });
    renderPage();
    expect(
      await screen.findByText(/does not watch it yet/),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /^Install/ }),
    ).not.toBeInTheDocument();
    // The command is the one of host-sync, not the reinstall of install.sh.
    expect(screen.getAllByText("sudo regulus host-sync").length).toBeGreaterThan(0);
    expect(screen.queryByText(/install\.sh --version/)).not.toBeInTheDocument();
  });

  // #378: the server's own update policy is not a failed installation.
  it("says a refusal by the update policy is the server's own policy, not a failure", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...base,
            apply_enabled: true,
            last_apply: {
              version: "0.2.0",
              from: "0.1.0",
              outcome: "failed",
              refused: "policy",
              code: "policy_major",
              args: { version: "0.2.0", max: "0" },
              message: "english text",
              at: now,
            },
          },
        },
      ],
    });
    renderPage();
    expect(
      await screen.findByText(/own update policy does not allow it/),
    ).toBeInTheDocument();
    // Not the red alert of a failed installation.
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("does not offer to download or install a version the policy forbids", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...ready,
            policy_refusal: {
              version: "0.2.0",
              code: "policy_channel",
              args: { version: "0.2.0", channel: "beta", max: "stable" },
              message: "english text",
            },
          },
        },
      ],
    });
    renderPage();
    expect(
      await screen.findByText(/own update policy does not allow version 0.2.0/),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /^Install/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /^Download/ }),
    ).not.toBeInTheDocument();
  });

  it("says a version was rolled back, and when nothing picks the request up", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...base,
            apply_enabled: true,
            last_apply: {
              version: "0.2.0",
              from: "0.1.0",
              outcome: "rolled_back",
              message: "the new version did not come up",
              at: now,
            },
          },
        },
      ],
    });
    renderPage();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /Version 0.2.0 did not start properly, so the previous version was put back. the new version did not come up/,
    );
    vi.unstubAllGlobals();
    mockHub({
      "GET /api/updates": [
        { data: { ...ready, applying: true, apply_stalled: true } },
      ],
    });
    renderPage();
    expect(
      await screen.findByText(/systemctl enable --now regulus-update.path/),
    ).toBeInTheDocument();
  });

  // #338: a hub without its local status socket says why, and what it means for an update.
  it("tells the administrator when the hub has no local status socket", async () => {
    mockHub({
      "GET /api/updates": [
        {
          data: {
            ...base,
            status_socket:
              "the path of the socket is 120 bytes, longer than the 107 a Unix socket allows",
          },
        },
      ],
    });
    renderPage();
    expect(
      await screen.findByText(/This hub has no local status socket/),
    ).toHaveTextContent(/longer than the 107/);
  });

  it("says nothing about the status socket when the hub has one", async () => {
    mockHub({ "GET /api/updates": [{ data: base }] });
    renderPage();
    await screen.findByText(/0\.1\.0/);
    expect(
      screen.queryByText(/no local status socket/),
    ).not.toBeInTheDocument();
  });

  it("saves the automatic mode with its maintenance window", async () => {
    const calls = mockHub({
      "GET /api/updates": [{ data: { ...base, apply_enabled: true } }],
      "PUT /api/updates/settings": [
        {
          data: {
            ...base,
            apply_enabled: true,
            mode: "automatic",
            window_start: "02:30",
            window_end: "04:00",
          },
        },
      ],
    });
    renderPage();
    await userEvent.click(
      await screen.findByRole("switch", { name: "Download updates automatically" }),
    );
    await userEvent.click(
      screen.getByRole("switch", { name: "Apply updates automatically" }),
    );
    const from = screen.getByLabelText("Window starts");
    const to = screen.getByLabelText("Window ends");
    fireEvent.change(from, { target: { value: "02:30" } });
    fireEvent.change(to, { target: { value: "04:00" } });
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(calls).toContainEqual({
        method: "PUT",
        path: "/api/updates/settings",
        body: {
          mode: "automatic",
          channel: "stable",
          window_start: "02:30",
          window_end: "04:00",
        },
      }),
    );
  });

  it("does not offer the automatic mode where installing is not set up", async () => {
    mockHub({ "GET /api/updates": [{ data: base }] });
    renderPage();
    expect(
      await screen.findByRole("switch", { name: "Apply updates automatically" }),
    ).toBeDisabled();
    expect(
      screen.getByText(/Installing is not set up on this hub/),
    ).toBeInTheDocument();
  });

  it("updates the servers that are behind, a wave at a time", async () => {
    const calls = mockHub({
      "GET /api/updates": [{ data: base }],
      "GET /api/updates/rollout": [
        {
          data: {
            ...idle,
            candidates: [
              { ...web1, status: "pending" },
              { ...web2, status: "pending" },
            ],
          },
        },
      ],
      "POST /api/updates/rollout": [
        {
          status: 202,
          data: {
            ...idle,
            state: "running",
            wave_size: 3,
            agents: [
              { ...web1, status: "offered" },
              { ...web2, status: "pending" },
            ],
          },
        },
      ],
    });
    renderPage();
    expect(
      await screen.findByText("2 servers run an older version."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("list", { name: "Servers behind" }),
    ).toHaveTextContent("web1 runs 0.1.0");
    await userEvent.selectOptions(
      screen.getByRole("combobox", { name: "At a time" }),
      "3",
    );
    await userEvent.click(
      screen.getByRole("button", { name: "Update 2 servers to 0.2.0" }),
    );
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);
    await userEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Confirm" }));
    await waitFor(() =>
      expect(calls).toContainEqual({
        method: "POST",
        path: "/api/updates/rollout",
        body: { wave_size: 3 },
      }),
    );
    const progress = await screen.findByRole("list", {
      name: "Update progress",
    });
    expect(progress).toHaveTextContent("web1 (0.1.0): fetching the update");
    expect(progress).toHaveTextContent("web2 (0.1.0): waiting");
    expect(screen.getByText(/3 at a time/)).toBeInTheDocument();
  });

  it("follows the rollout to the end and shows what failed", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const running: RolloutStatus = {
      ...idle,
      state: "running",
      wave_size: 1,
      agents: [
        { ...web1, status: "installing" },
        { ...web2, status: "pending" },
      ],
    };
    const failed: RolloutStatus = {
      ...idle,
      state: "failed",
      finished_at: now,
      agents: [
        {
          ...web1,
          status: "failed",
          message:
            "the server came back with version 0.1.0: the update did not take and was rolled back",
        },
        { ...web2, status: "skipped" },
      ],
    };
    mockHub({
      "GET /api/updates": [{ data: base }],
      "GET /api/updates/rollout": [{ data: running }, { data: failed }],
    });
    renderPage();
    expect(
      await screen.findByRole("list", { name: "Update progress" }),
    ).toHaveTextContent("installing, waiting for it to come back");
    await vi.advanceTimersByTimeAsync(2100);
    const last = await screen.findByRole("list", { name: "Last update" });
    expect(last).toHaveTextContent(
      "web1 (0.1.0): failed — the server came back with version 0.1.0",
    );
    expect(last).toHaveTextContent("web2 (0.1.0): not tried");
    expect(screen.getByText(/stopped by a failure/)).toBeInTheDocument();
  });

  it("stops a rollout", async () => {
    const running: RolloutStatus = {
      ...idle,
      state: "running",
      wave_size: 1,
      agents: [{ ...web1, status: "installing" }],
    };
    const calls = mockHub({
      "GET /api/updates": [{ data: base }],
      "GET /api/updates/rollout": [{ data: running }],
      "POST /api/updates/rollout/stop": [
        {
          data: {
            ...idle,
            state: "stopped",
            finished_at: now,
            agents: [
              {
                ...web1,
                status: "unknown",
                message:
                  "the update of the servers was stopped before this server's result was known",
              },
            ],
          },
        },
      ],
    });
    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: "Stop" }));
    await waitFor(() =>
      expect(calls).toContainEqual({
        method: "POST",
        path: "/api/updates/rollout/stop",
        body: {},
      }),
    );
    expect(
      await screen.findByText(/Last update of the servers: stopped/),
    ).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "Last update" })).toHaveTextContent(
      "web1 (0.1.0): result unknown — the update",
    );
  });

  // After the hub was updated and restarted its servers have not reconnected:
  // the page says they are behind and will be updatable, instead of "all up to
  // date" (#531), and picks them up as candidates on its own when they connect,
  // without a reload.
  it("lists servers that have not reconnected, then offers them without a reload", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      mockHub({
        "GET /api/updates": [{ data: base }],
        "GET /api/updates/rollout": [
          { data: { ...idle, waiting: [web1, web2] } },
          { data: { ...idle, candidates: [web1, web2], waiting: [] } },
        ],
      });
      renderPage();
      expect(
        await screen.findByText(
          "2 servers run an older version and have not reconnected yet. They can be updated as soon as they connect.",
        ),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("list", {
          name: "Servers behind that are not connected",
        }),
      ).toHaveTextContent("web1 runs 0.1.0");
      expect(screen.queryByText(/All servers are up to date/)).toBeNull();
      expect(
        screen.queryByRole("button", { name: /Update 2 servers/ }),
      ).toBeNull();

      await act(async () => {
        await vi.advanceTimersByTimeAsync(5_500);
      });
      expect(
        await screen.findByRole("button", {
          name: "Update 2 servers to 0.2.0",
        }),
      ).toBeInTheDocument();
      expect(screen.queryByText(/have not reconnected yet/)).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("says when no server is behind", async () => {
    mockHub({ "GET /api/updates": [{ data: base }] });
    renderPage();
    expect(
      await screen.findByText("All servers are up to date (0.2.0)."),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /^Update/ }),
    ).not.toBeInTheDocument();
  });
});
