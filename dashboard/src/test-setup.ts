import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterEach, beforeEach, vi } from "vitest";
import { FakeSocket } from "./fake-socket";
import { dropProfiles } from "./profiles";

// Vitest globals are off, so Testing Library cannot register its own cleanup.
afterEach(() => {
  cleanup();
  // The language choice is saved in the browser; no test may leak it.
  window.localStorage.clear();
  // Nor the last answers kept for a reload while the hub is down (#903).
  window.sessionStorage.clear();
  // Nor the profiles kept for the account menu and the Accounts table (#900).
  dropProfiles();
});

// No test may open a real connection: the live stream is a fake that does
// nothing unless a test drives it.
beforeEach(() => {
  FakeSocket.reset();
  vi.stubGlobal("WebSocket", FakeSocket);
});
