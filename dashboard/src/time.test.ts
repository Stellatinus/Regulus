import { afterEach, describe, expect, it } from "vitest";
import { formatDate, formatDateTime, formatTime, setDisplayZone } from "./time";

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
});
