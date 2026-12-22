import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { canOpen } from "./access";
import type { User } from "./api";
import { Availability } from "./components";
import { LanguageProvider } from "./i18n";
import { ADMIN_PERMISSIONS, VIEWER_PERMISSIONS } from "./test-users";

const user = (permissions: string[]): User => ({ username: "u", role: "r", permissions, created_at: "", disabled: false, two_factor: false });

describe("the rule of what is drawn (UX-3)", () => {
  it("opens a section only for who holds a permission of it", () => {
    expect(canOpen(user(VIEWER_PERMISSIONS), "nodes")).toBe(true);
    for (const s of ["disks", "services", "automations"] as const) expect(canOpen(user(VIEWER_PERMISSIONS), s)).toBe(false);
    expect(canOpen(user(["apps.manage"]), "services")).toBe(true);
    expect(canOpen(user([]), "nodes")).toBe(false);
    for (const s of ["nodes", "disks", "services", "automations"] as const) expect(canOpen(user(ADMIN_PERMISSIONS), s)).toBe(true);
  });

  it("says why, and locks what is not ready", () => {
    render(
      <LanguageProvider>
        <Availability state="unavailable" reason="Off here." action={<a href="#/x">Turn on</a>} />
        <Availability state="beta" reason="Partly built.">
          <input aria-label="field" />
        </Availability>
      </LanguageProvider>,
    );
    expect(screen.getByText("Unavailable")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Turn on" })).toBeInTheDocument();
    expect(screen.getByText("Beta")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "field" })).toBeDisabled();
  });
});
