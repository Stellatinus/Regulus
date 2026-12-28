import { render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { NetworkSetupCard } from "./settings/NetworkSetupCard";

afterEach(() => vi.unstubAllGlobals());

// ARCH-9: a wrong network setting can lock everyone out, so it is saved from
// the hub's console only.
test("the network card validates, shows the command and offers no save", () => {
  vi.stubGlobal("fetch", vi.fn(() => new Promise(() => {})));
  render(<NetworkSetupCard />);
  expect(screen.getByRole("button", { name: "Validate" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: /save/i })).toBeNull();
  expect(screen.getByText("sudo regulus setup-network")).toBeTruthy();
});
