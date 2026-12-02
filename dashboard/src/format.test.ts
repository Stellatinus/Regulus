import { describe, expect, it } from "vitest";
import { formatAgo, formatBytes, formatDuration, formatPercent, formatRate } from "./format";
import { translate } from "./i18n";

const italian = (key: Parameters<typeof translate>[1], params?: Record<string, string | number>) => translate("it", key, params);

describe("formatDuration", () => {
  it.each([
    [0, "0s"],
    [8, "8s"],
    [310, "5m 10s"],
    [7500, "2h 5m"],
    [3 * 86400 + 4 * 3600, "3d 4h"],
    [-5, "0s"],
  ])("%d seconds is %s", (seconds, want) => {
    expect(formatDuration(seconds)).toBe(want);
  });
});

describe("formatAgo", () => {
  it("handles a missing timestamp", () => {
    expect(formatAgo(null)).toBe("never");
  });

  it("is relative to now", () => {
    const now = Date.parse("2026-10-25T12:00:10Z");
    expect(formatAgo("2026-10-25T12:00:00Z", now)).toBe("10s ago");
  });
});

describe("formatBytes", () => {
  it("uses binary units", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(1536)).toBe("1.5 KiB");
    expect(formatBytes(16_000_000 * 1024)).toBe("15.3 GiB");
    expect(formatBytes(200 * 1024 ** 3)).toBe("200 GiB");
    expect(formatBytes(-5)).toBe("0 B");
  });

  it("formats rates", () => {
    expect(formatRate(2048)).toBe("2.0 KiB/s");
  });
});

describe("formatPercent", () => {
  it("keeps a decimal below 10", () => {
    expect(formatPercent(0)).toBe("0.0%");
    expect(formatPercent(7.26)).toBe("7.3%");
    expect(formatPercent(42.4)).toBe("42%");
    expect(formatPercent(100)).toBe("100%");
  });
});

describe("in Italian", () => {
  it("writes durations with Italian unit letters", () => {
    expect(formatDuration(3 * 86400 + 4 * 3600, italian)).toBe("3g 4h");
    expect(formatDuration(310, italian)).toBe("5m 10s");
  });

  it("says how long ago, and never", () => {
    const now = Date.parse("2026-10-25T12:00:10Z");
    expect(formatAgo("2026-10-25T12:00:00Z", now, italian)).toBe("10s fa");
    expect(formatAgo(null, now, italian)).toBe("mai");
  });

  it("is the same English as before without a translator", () => {
    const now = Date.parse("2026-10-25T12:00:10Z");
    expect(formatAgo("2026-10-25T12:00:00Z", now)).toBe("10s ago");
    expect(formatAgo(null)).toBe("never");
  });
});

describe("version levels", () => {
  it("reads the level and says a version the way a person does", async () => {
    const { versionLevel, levelLowers, versionLabel } = await import("./format");
    expect(versionLevel("0.5.0")).toBe("stable");
    expect(versionLevel("0.4.1-beta.4")).toBe("beta");
    expect(versionLevel("1.0.0-rc.1")).toBe("beta");
    expect(versionLevel("0.5.0-alpha.1")).toBe("alpha");
    expect(levelLowers("0.4.1-beta.4", "0.5.0-alpha.1")).toBe(true);
    expect(levelLowers("0.5.0-alpha.1", "0.4.1-beta.4")).toBe(false);
    expect(levelLowers("0.4.1-beta.4", "0.4.1-beta.5")).toBe(false);
    expect(versionLabel("0.4.1-beta.4")).toBe("0.4.1 beta 4");
    expect(versionLabel("v1.0.0")).toBe("1.0.0");
  });
});
