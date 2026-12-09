// The socket the dashboard keeps open to the hub: the part of WebSocket the
// provider uses (so tests can supply a fake) and the reconnection timing.

// The part of WebSocket that the provider uses, so tests can supply a fake.
export interface SocketLike {
  onopen: (() => void) | null;
  onmessage: ((event: { data: unknown }) => void) | null;
  // The browser passes a CloseEvent; code and reason tell why the hub closed.
  onclose: ((event?: { code?: number; reason?: string }) => void) | null;
  onerror: (() => void) | null;
  close(): void;
}

export type SocketFactory = (url: string) => SocketLike;

export const browserSocket: SocketFactory = (url) => new WebSocket(url) as unknown as SocketLike;

const MAX_RETRY_MS = 15000;
export const CLOCK_MS = 5000;
// A connection counts as working, and the wait before reconnecting goes back
// to the first one, only after it stayed open this long: a hub that accepts
// and closes at once must not be hammered.
export const STABLE_MS = 5000;
// The hub closes the stream with this code and reason when the browser reads
// too slowly (internal/hub/stream.go). Reconnecting at once would only repeat
// it, so the first wait is at least this long.
export const POLICY_VIOLATION = 1008;
export const TOO_SLOW_RETRY_MS = 5000;

// retryDelay is the wait before the next attempt after failures failed ones:
// it doubles up to a ceiling, and a random half of it is left out so that
// many dashboards cut off together do not come back together.
export function retryDelay(firstMs: number, failures: number, random = Math.random): number {
  const ceiling = Math.min(firstMs * 2 ** failures, MAX_RETRY_MS);
  return Math.round(ceiling / 2 + (random() * ceiling) / 2);
}
