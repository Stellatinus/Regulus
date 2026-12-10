import { QUICK_MAX_COMMANDS, QUICK_MAX_COMMAND_LENGTH, QUICK_MAX_STEPS, type QuickCommand } from "../../api";

// Quick commands that run as a chain. A step is typed into the shell followed
// by a printf that prints an OSC 777 sequence with the exit status; xterm
// parses the sequence (it is never drawn), which is how the end of the step
// is known without guessing from timing.

export const DONE_OSC = 777;
export const DONE_TAG = "regulus-done";

// The time a step may run before the chain gives up (10 minutes).
export const STEP_TIMEOUT_MS = 10 * 60 * 1000;

// stepLine is what is typed for one step: the command, then the report of its
// status on the next line, ended by Enter. The report goes on its own line
// because a step ending in a comment (`#...`) or in `&` would otherwise take
// the `;` and the printf into the comment or into a syntax error, and the
// chain would wait forever for a report that never comes. A command that
// reads from the terminal still gets the report when it ends; while it waits
// for input the chain stays on that step, and Stop (or the 10-minute limit)
// ends it as before.
export const stepLine = (command: string): string => `${command}\nprintf '\\033]777;${DONE_TAG};%s\\007' "$?"\r`;

// plainLines is what is typed for a command whose report is off: every step as
// written, one after another at once (the shell reads them in order), ended by
// Enter. Nothing waits for a report, so the chain has no progress and no
// result to show (#722, option A).
export const plainLines = (command: QuickCommand): string => command.steps.map((s) => `${s.command}\r`).join("");

// parseDone reads the data of an OSC 777 sequence ("regulus-done;<status>"):
// the exit status, or null when it is some other 777 notification.
export function parseDone(data: string): number | null {
  const m = new RegExp(`^${DONE_TAG};(\\d{1,3})$`).exec(data);
  return m ? Number(m[1]) : null;
}

export type ChainState =
  | { kind: "running"; command: QuickCommand; step: number }
  | { kind: "failed"; command: QuickCommand; step: number; status: number }
  | { kind: "timeout"; command: QuickCommand; step: number }
  | { kind: "stopped"; command: QuickCommand; step: number }
  // clean is false when the chain went on after a step that failed (a command
  // that does not stop on error): the outcome is then "in between".
  | { kind: "done"; command: QuickCommand; clean: boolean };

// chainOutcome is what the chip shows once the chain is over, from the result
// and not from the kind of command: "ok" (green) every step worked, "warn"
// (yellow) it ended with problems on the way or was stopped by the user, "bad"
// (red) it failed or ran out of time. null while it is still running.
export type ChainOutcome = "ok" | "warn" | "bad";
export function chainOutcome(chain: ChainState | null): ChainOutcome | null {
  if (!chain) return null;
  switch (chain.kind) {
    case "running":
      return null;
    case "done":
      return chain.clean ? "ok" : "warn";
    case "stopped":
      return "warn";
    case "failed":
    case "timeout":
      return "bad";
  }
}

// The problems the editor can show; each is a message key with its position.
export type QuickProblem =
  | { key: "nodes.terminal.quick.errNameEmpty"; command: number }
  | { key: "nodes.terminal.quick.errNoSteps"; command: number }
  | { key: "nodes.terminal.quick.errTooManySteps"; command: number }
  | { key: "nodes.terminal.quick.errStepEmpty"; command: number; step: number }
  | { key: "nodes.terminal.quick.errStepLong"; command: number; step: number }
  | { key: "nodes.terminal.quick.errStepNewline"; command: number; step: number }
  | { key: "nodes.terminal.quick.errTooMany"; command: number };

// validateQuickCommands applies the hub's limits: at most 50 commands, 1 to 20
// steps each, a step of 1 to 1000 characters on one line, a name.
export function validateQuickCommands(commands: QuickCommand[]): QuickProblem[] {
  const out: QuickProblem[] = [];
  if (commands.length > QUICK_MAX_COMMANDS) out.push({ key: "nodes.terminal.quick.errTooMany", command: 0 });
  commands.forEach((c, i) => {
    if (c.name.trim() === "") out.push({ key: "nodes.terminal.quick.errNameEmpty", command: i });
    if (c.steps.length < 1) out.push({ key: "nodes.terminal.quick.errNoSteps", command: i });
    if (c.steps.length > QUICK_MAX_STEPS) out.push({ key: "nodes.terminal.quick.errTooManySteps", command: i });
    c.steps.forEach((s, j) => {
      if (/[\r\n]/.test(s.command)) out.push({ key: "nodes.terminal.quick.errStepNewline", command: i, step: j });
      else if (s.command.trim() === "") out.push({ key: "nodes.terminal.quick.errStepEmpty", command: i, step: j });
      else if (s.command.length > QUICK_MAX_COMMAND_LENGTH) out.push({ key: "nodes.terminal.quick.errStepLong", command: i, step: j });
    });
  });
  return out;
}
