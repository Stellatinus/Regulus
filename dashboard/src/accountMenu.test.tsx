import { act, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AccountMenu } from "./chrome/AccountMenu";
import { LanguageProvider } from "./i18n";
import { notifyProfileChanged, type User } from "./api";
import { ADMIN_PERMISSIONS } from "./test-users";

const user: User = { username: "gina", role: "admin", permissions: ADMIN_PERMISSIONS, created_at: new Date().toISOString(), disabled: false, two_factor: false };

function mockProfile(profile: () => unknown) {
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string) =>
      path === "/api/account/profile"
        ? Promise.resolve({ ok: true, status: 200, json: () => Promise.resolve(profile()) })
        : Promise.resolve({ ok: false, status: 404, json: () => Promise.resolve({}) }),
    ),
  );
}

afterEach(() => vi.unstubAllGlobals());

// The account menu shows the name and the picture of the account (#900); the
// username stays the handle.
describe("AccountMenu", () => {
  it("shows the name and the picture, with the username as the handle", async () => {
    mockProfile(() => ({ first_name: "Gina", last_name: "Rossi", email: "", has_picture: true, picture_version: 3 }));
    const { container } = render(
      <LanguageProvider>
        <AccountMenu user={user} signOut={() => Promise.resolve()} />
      </LanguageProvider>,
    );
    expect((await screen.findAllByText("Gina Rossi")).length).toBeGreaterThan(0);
    expect(screen.getByRole("button", { name: /Gina Rossi/ })).toBeInTheDocument();
    expect(screen.getByText("@gina")).toBeInTheDocument();
    expect(container.querySelector("img")).toHaveAttribute("src", "/api/account/picture?v=3");
  });

  it("shows the username and its first letters when the account has no profile, and reads the profile again when it changes", async () => {
    let profile: object = { first_name: "", last_name: "", email: "", has_picture: false };
    mockProfile(() => profile);
    render(
      <LanguageProvider>
        <AccountMenu user={user} signOut={() => Promise.resolve()} />
      </LanguageProvider>,
    );
    expect((await screen.findAllByText("gina")).length).toBeGreaterThan(0);
    expect(screen.getAllByText("gi").length).toBeGreaterThan(0);
    expect(screen.queryByText("@gina")).not.toBeInTheDocument();
    profile = { first_name: "Gina", last_name: "Rossi", email: "", has_picture: false };
    act(() => notifyProfileChanged());
    expect((await screen.findAllByText("Gina Rossi")).length).toBeGreaterThan(0);
    expect(screen.getAllByText("GR").length).toBeGreaterThan(0);
  });
});
