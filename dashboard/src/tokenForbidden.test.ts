// @ts-expect-error the dashboard has no Node type definitions; vitest runs in Node
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { TOKEN_FORBIDDEN_PERMISSIONS } from "./api";

// ARCH-6 (#1053): TOKEN_FORBIDDEN_PERMISSIONS is a copy of `tokenForbidden` in
// internal/auth/apitoken.go, which the hub enforces. A copy is allowed only with
// a test that fails when the two differ: this is that test. It reads the Go
// sources, so a permission added to or removed from one list and not the other
// breaks the build, not a user.
const goFile = (name: string): string => readFileSync(`../internal/auth/${name}`, "utf8") as string;

// hubForbidden returns the permission strings of `var tokenForbidden = []string{...}`.
function hubForbidden(): string[] {
  const m = /var tokenForbidden = \[\]string\{([^}]*)\}/.exec(goFile("apitoken.go"));
  expect(m, "tokenForbidden in internal/auth/apitoken.go").not.toBeNull();
  const consts = new Map<string, string>();
  for (const c of goFile("permissions.go").matchAll(/\b(Perm\w+)\s*=\s*"([^"]+)"/g)) consts.set(c[1], c[2]);
  return (m as RegExpExecArray)[1]
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean)
    .map((name) => {
      const value = consts.get(name);
      expect(value, `${name} in internal/auth/permissions.go`).toBeDefined();
      return value as string;
    });
}

describe("TOKEN_FORBIDDEN_PERMISSIONS", () => {
  it("lists exactly the permissions the hub's tokenForbidden refuses", () => {
    expect([...TOKEN_FORBIDDEN_PERMISSIONS].sort()).toEqual(hubForbidden().sort());
  });
});
