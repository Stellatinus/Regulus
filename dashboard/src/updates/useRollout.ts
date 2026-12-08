import { useEffect, useState } from "react";
import { ApiError, fetchRollout, type RolloutStatus } from "../api";
import { useConnection } from "../LiveProvider";
import { useSession } from "../session";
import { errorMessage } from "../useApiList";
import { IDLE_POLL_MS, POLL_MS } from "./shared";

// useRollout keeps the state of updating the servers for the whole page (the
// per-server cards and the section below them read the same one). It is read
// when the page opens, again whenever the stream to the hub comes back (the
// hub may have restarted on a new version, and the answer kept here belongs to
// the old one, #531), and every few seconds after that, faster while a rollout
// runs.
export function useRollout(
  hubVersion: string,
): [RolloutStatus | null, (r: RolloutStatus) => void, string] {
  const session = useSession();
  const expired = session?.expired;
  const connection = useConnection();
  const [rollout, setRollout] = useState<RolloutStatus | null>(null);
  const [error, setError] = useState("");
  const running = rollout?.state === "running";
  useEffect(() => {
    // The hub's version arrives with the page's own state; reading before it
    // would read twice, and again when it changes means "an update finished"
    // (the servers behind it are not the same as before).
    if (!hubVersion) return;
    const controller = new AbortController();
    fetchRollout(controller.signal).then(
      (r) => {
        setRollout(r);
        setError("");
      },
      (err: unknown) => {
        if (controller.signal.aborted) return;
        if (err instanceof ApiError && err.status === 401) expired?.();
        else setError(errorMessage(err));
      },
    );
    return () => controller.abort();
  }, [expired, connection, hubVersion]);
  useEffect(() => {
    const controller = new AbortController();
    const timer = window.setInterval(
      () => {
        // A hub that is restarting makes a read fail; the next one answers.
        fetchRollout(controller.signal).then(setRollout, () => undefined);
      },
      running ? POLL_MS : IDLE_POLL_MS,
    );
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [running]);
  return [rollout, setRollout, error];
}
