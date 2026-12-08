import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { RolesPanel } from "../RolesPanel";
import type { PermissionInfo, RoleInfo } from "../api";
import { DetailsDialog } from "./Modal";

function Opener() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button onClick={() => setOpen(true)}>Open it</button>
      {open && (
        <DetailsDialog title="The details" onClose={() => setOpen(false)} footer={<button>Footer action</button>}>
          <p>The long body</p>
        </DetailsDialog>
      )}
    </>
  );
}

describe("DetailsDialog (#619)", () => {
  it("has a title, a body and a close button, and closes with the button, Escape and a tap on the backdrop", async () => {
    const u = userEvent.setup();
    const { container } = render(<Opener />);
    for (const how of ["button", "escape", "backdrop"]) {
      await u.click(screen.getByRole("button", { name: "Open it" }));
      const dialog = screen.getByRole("dialog", { name: "The details" });
      expect(dialog).toHaveTextContent("The long body");
      expect(dialog).toHaveTextContent("Footer action");
      expect(dialog.querySelector(".details-body")).not.toBeNull();
      if (how === "button") await u.click(screen.getByRole("button", { name: "Close" }));
      else if (how === "escape") await u.keyboard("{Escape}");
      else await u.pointer([{ target: document.querySelector(".node-backdrop") as HTMLElement, keys: "[MouseLeft]" }]);
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    }
    expect(container).not.toHaveAttribute("inert");
  });

  it("stops the page behind from scrolling and from being used, and gives focus back to what opened it", async () => {
    const u = userEvent.setup();
    const { container } = render(<Opener />);
    const opener = screen.getByRole("button", { name: "Open it" });
    await u.click(opener);
    expect(document.body.style.overflow).toBe("hidden");
    expect(container).toHaveAttribute("inert");
    await u.keyboard("{Escape}");
    expect(document.body.style.overflow).toBe("");
    expect(opener).toHaveFocus();
  });

  it("keeps Tab inside", async () => {
    const u = userEvent.setup();
    render(<Opener />);
    await u.click(screen.getByRole("button", { name: "Open it" }));
    const dialog = screen.getByRole("dialog");
    for (let i = 0; i < 4; i++) {
      await u.tab();
      expect(dialog).toContainElement(document.activeElement as HTMLElement);
    }
  });
});

describe("Roles on a phone (#619)", () => {
  const permissions: PermissionInfo[] = ["a.read", "b.read", "c.read", "d.read", "e.read"].map((id) => ({ id, description: id }));
  const roles: RoleInfo[] = [
    { name: "admin", description: "Everything", builtin: true, permissions: permissions.map((p) => p.id), users: 1 },
    { name: "viewer", description: "", builtin: true, permissions: ["a.read"], users: 3 },
  ];

  it("draws small cards without the repeated labels, a few permissions and an ellipsis, and opens the full list in the shared dialog", async () => {
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: true, media: query, addEventListener: () => {}, removeEventListener: () => {} }));
    const u = userEvent.setup();
    render(<RolesPanel roles={roles} permissions={permissions} onChanged={() => {}} />);
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    expect(screen.queryByText("Users")).not.toBeInTheDocument();
    const admin = screen.getByRole("button", { name: /admin/ });
    expect(admin).toHaveTextContent("1 account");
    expect(admin).toHaveTextContent("a.read, b.read, c.read…");
    expect(admin).not.toHaveTextContent("d.read");
    expect(screen.getByRole("button", { name: /viewer/ })).toHaveTextContent("3 accounts");
    expect(screen.getByRole("button", { name: /viewer/ })).not.toHaveTextContent("…");
    await u.click(admin);
    const dialog = screen.getByRole("dialog", { name: /admin/ });
    for (const p of permissions) expect(dialog).toHaveTextContent(p.id);
    vi.unstubAllGlobals();
  });
});
