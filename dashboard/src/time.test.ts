import { afterEach, describe, expect, it } from "vitest";
import { formatDate, formatDateTime, formatTime, formatWindowInDisplayZone, setDisplayZone } from "./time";

const at = "2026-06-30T23:30:00Z";

afterEach(() => setDisplayZone(""));

describe("dates in the account's time zone", () => {
  it("writes them in the chosen zone", () => {
    setDisplayZone("Asia/Tokyo");
    const tz = { timeZone: "Asia/Tokyo" };
    expect(formatDateTime(at)).toBe(new Date(at).toLocaleString(undefined, tz));
    expect(formatDate(at)).toBe(new Date(at).toLocaleDateString(undefined, tz));
    expect(formatTime(at)).toBe(new Date(at).toLocaleTimeString(undefined, tz));
  });

  it("uses the browser's zone when unset or unknown here", () => {
    for (const z of ["", "Not/AZone"]) {
      setDisplayZone(z);
      expect(formatDateTime(at)).toBe(new Date(at).toLocaleString());
    }
  });

  it("converts a daily window from another zone into the display zone", () => {
    setDisplayZone("UTC");
    expect(formatWindowInDisplayZone("03:00", "05:00", "UTC")).toBeNull();
    const conv = formatWindowInDisplayZone("03:00", "05:00", "Asia/Tokyo");
    expect(conv).toEqual({ start: "18:00", end: "20:00", zone: "UTC" });
  });
});
