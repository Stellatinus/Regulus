import { useCallback, useEffect, useRef, useState } from "react";
import type { QuickCommand } from "../../api";
import { STEP_TIMEOUT_MS, plainLines, stepLine, type ChainState } from "./terminalChain";
import type { ChainListener, SessionState } from "./useTerminalSocket";

// The progress of the quick-command chain of one terminal (terminalChain.ts
// holds the pure part). `setWaiter` (from useXterm) says who gets the exit
// status a step reports; `listen` (from useTerminalSocket) is told when the
// user types or the session ends. This hook is made after both, because it
// needs the sendBytes of the connection.
export function useChain(
  state: SessionState,
  sendBytes: (text: string) => void,
  setWaiter: (fn: ((status: number) => void) | null) => void,
  listen: (l: ChainListener) => void,
) {
  const [chain, setChain] = useState<ChainState | null>(null);
  // The running chain: cancel ends the wait of the current step.
  const run = useRef<{ cancel: (why: "stopped" | "timeout") => void } | null>(null);

  // The chain of a quick command: step 1 and its report, then the next once
  // the report came, up to the first failure when the command says so.
  const runQuick = useCallback(
    async (command: QuickCommand) => {
      if (run.current || state !== "live") return;
      if (!command.report_result) {
        // No report: nothing is waited for and nothing can be shown. The steps
        // are typed one after another at once, as if they were typed by hand
        // (#722, option A).
        sendBytes(plainLines(command));
        return;
      }
      let cancel: (why: "stopped" | "timeout") => void = () => {};
      run.current = { cancel: (why) => cancel(why) };
      const total = command.steps.length;
      let ended: ChainState = { kind: "done", command, clean: true };
      let problems = 0;
      for (let i = 0; i < total; i++) {
        setChain({ kind: "running", command, step: i + 1 });
        const result = await new Promise<{ status: number } | { stop: "stopped" | "timeout" }>((resolve) => {
          const timer = setTimeout(() => resolve({ stop: "timeout" }), STEP_TIMEOUT_MS);
          setWaiter((status) => {
            clearTimeout(timer);
            resolve({ status });
          });
          cancel = (why) => {
            clearTimeout(timer);
            resolve({ stop: why });
          };
          sendBytes(stepLine(command.steps[i].command));
        });
        setWaiter(null);
        if ("stop" in result) {
          // Ctrl-C ends a step that waits for input or runs on.
          sendBytes("\x03");
          ended = { kind: result.stop, command, step: i + 1 };
          break;
        }
        if (result.status !== 0 && command.stop_on_error) {
          ended = { kind: "failed", command, step: i + 1, status: result.status };
          break;
        }
        if (result.status !== 0) problems++;
      }
      if (ended.kind === "done" && problems > 0) ended = { kind: "done", command, clean: false };
      run.current = null;
      setChain(ended);
    },
    [sendBytes, state, setWaiter],
  );

  const stopQuick = () => run.current?.cancel("stopped");

  useEffect(() => {
    listen({
      // Typing anything ends the colour a finished quick command left on its chip.
      typed: () => setChain((c) => (c && c.kind !== "running" ? null : c)),
      ended: () => run.current?.cancel("stopped"),
    });
  }, [listen]);

  return { chain, runQuick, stopQuick };
}
