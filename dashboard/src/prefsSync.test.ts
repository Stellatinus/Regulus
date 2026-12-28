import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  applyCachedPreferences,
  pushAccountPreferences,
  readCachedPreferences,
  setPrefsSyncEnabled,
  syncAccountPreferences,
} from "./prefsSync";

describe("account preferences sync (#1364)", () => {
  beforeEach(() => {
    window.localStorage.clear();
    setPrefsSyncEnabled(false);
  });

  afterEach(() => {
    vi.restoreAllMocks();
    setPrefsSyncEnabled(false);
  });

  it("applies hub preferences to localStorage cache and pushes updates", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      if (url.endsWith("/api/account/preferences") && (!init?.method || init.method === "GET")) {
        return new Response(
          JSON.stringify({
            preferences: {
              theme: "light",
              language: "it",
              style: "obsidian",
              density: "compact",
              node: {
                level: "essentials",
                loadAvg: false,
                essentials: ["cpu", "mem"],
                levelDefault: "urgent",
                loadAvgDefault: true,
                essentialsDefault: ["cpu"],
              },
              lab: { welcomeMinSeconds: 4 },
            },
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        );
      }
      if (url.endsWith("/api/account/preferences") && init?.method === "PUT") {
        return new Response(null, { status: 204 });
      }
      return new Response(null, { status: 404 });
    });

    await syncAccountPreferences();
    expect(window.localStorage.getItem("regulus.theme")).toBe("light");
    expect(window.localStorage.getItem("regulus.language")).toBe("it");
    expect(window.localStorage.getItem("regulus.style")).toBe("obsidian");
    expect(window.localStorage.getItem("regulus.density")).toBe("compact");
    expect(window.localStorage.getItem("regulus.node.level")).toBe("essentials");
    expect(window.localStorage.getItem("regulus.node.loadAvg")).toBe("off");
    expect(window.localStorage.getItem("regulus.node.essentials")).toBe("cpu,mem");
    expect(window.localStorage.getItem("regulus.node.level.default")).toBe("urgent");
    expect(window.localStorage.getItem("regulus.node.loadAvg.default")).toBe("on");
    expect(window.localStorage.getItem("regulus.node.essentials.default")).toBe("cpu");
    expect(window.localStorage.getItem("regulus.lab.welcomeMinSeconds")).toBe("4");

    applyCachedPreferences({ theme: "dark" });
    pushAccountPreferences();
    expect(fetchMock).toHaveBeenCalledWith(
      "/api/account/preferences",
      expect.objectContaining({ method: "PUT" }),
    );
    expect(readCachedPreferences()).toEqual({ theme: "dark" });
  });

  it("seeds hub when hub has null and localStorage cache has existing preferences", async () => {
    window.localStorage.setItem("regulus.theme", "light");
    window.localStorage.setItem("regulus.language", "en");

    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async (_input, init) => {
      if (!init?.method || init.method === "GET") {
        return new Response(JSON.stringify({ preferences: null }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      }
      return new Response(null, { status: 204 });
    });

    await syncAccountPreferences();
    const putCall = fetchMock.mock.calls.find((c) => c[1]?.method === "PUT");
    expect(putCall).toBeDefined();
    expect(JSON.parse(String(putCall?.[1]?.body))).toEqual({
      preferences: { theme: "light", language: "en" },
    });
  });
});
