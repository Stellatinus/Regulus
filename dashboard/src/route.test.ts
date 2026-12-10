import { describe, expect, it } from "vitest";
import { resetTokenFromHash, routeFromHash, serverHref, serverIdFromHash, serverTabFromHash, tabFromHash } from "./route";

describe("routeFromHash", () => {
  it.each([
    ["", "/"],
    ["#", "/"],
    ["#/", "/"],
    ["#/servers", "/servers"],
    ["#/users", "/users"],
    ["#/updates", "/updates"],
    ["#/account", "/account"],
    ["#/servers/agent-1", "/server"],
    ["#/servers/", "/"],
    ["#/reset/abc_DEF-1", "/reset"],
    ["#/reset/", "/"],
    ["#/reset", "/"],
    ["#/settings", "/settings"],
    ["#/settings/updates", "/settings"],
    ["#/users/roles", "/users"],
    ["#/plugins/store", "/plugins"],
    ["#/nowhere", "/"],
  ])("%j is %s", (hash, want) => {
    expect(routeFromHash(hash)).toBe(want);
  });
});

describe("resetTokenFromHash", () => {
  it.each([
    ["#/reset/abc_DEF-1", "abc_DEF-1"],
    ["#/reset/a%20b", "a b"],
    ["#/reset/", ""],
    ["#/users", ""],
    ["", ""],
  ])("%j is %j", (hash, want) => {
    expect(resetTokenFromHash(hash)).toBe(want);
  });
});

describe("server pages", () => {
  it.each([
    ["#/servers/agent-1", "agent-1"],
    ["#/servers/a%2Fb", "a/b"],
    ["#/servers/agent-1/terminal", "agent-1"],
    ["#/servers/a%2Fb/files", "a/b"],
    ["#/servers", ""],
    ["#/users", ""],
  ])("%j is %j", (hash, want) => {
    expect(serverIdFromHash(hash)).toBe(want);
  });

  it("builds an address that reads back", () => {
    expect(serverIdFromHash(serverHref("we/ird id"))).toBe("we/ird id");
    expect(serverIdFromHash(serverHref("we/ird id", "terminal"))).toBe("we/ird id");
    expect(serverTabFromHash(serverHref("we/ird id", "terminal"))).toBe("terminal");
  });

  it("carries the part of the node window in the address, nothing for General", () => {
    expect(serverHref("local")).toBe("#/servers/local");
    expect(serverHref("local", "")).toBe("#/servers/local");
    expect(serverHref("local", "terminal")).toBe("#/servers/local/terminal");
    expect(serverHref("local", "files")).toBe("#/servers/local/files");
    expect(serverHref("local", "disks")).toBe("#/servers/local/disks");
    expect(routeFromHash("#/servers/local/terminal")).toBe("/server");
  });
});

describe("serverTabFromHash", () => {
  it.each([
    ["#/servers/local", ""],
    ["#/servers/local/terminal", "terminal"],
    ["#/servers/local/files", "files"],
    ["#/servers/local/disks", "disks"],
    ["#/servers", ""],
    ["#/users", ""],
    ["", ""],
  ])("%j is %j", (hash, want) => {
    expect(serverTabFromHash(hash)).toBe(want);
  });
});

describe("tabFromHash", () => {
  it.each([
    ["#/settings/updates", "updates"],
    ["#/users/roles", "roles"],
    ["#/users/a%20b", "a b"],
    ["#/settings", ""],
    ["#/servers/x", ""],
    ["", ""],
  ])("%j is %j", (hash, want) => {
    expect(tabFromHash(hash)).toBe(want);
  });
});
