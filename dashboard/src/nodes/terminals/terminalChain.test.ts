import { describe, expect, it } from "vitest";
import type { QuickCommand } from "../../api";
import { parseDone, plainLines, stepLine, validateQuickCommands } from "./terminalChain";

const cmd = (over: Partial<QuickCommand> = {}): QuickCommand => ({ id: "1", name: "Update", steps: [{ command: "sudo apt update" }], stop_on_error: true, report_result: true, ...over });

describe("the end of a step", () => {
  it("types the command and then a printf of the exit status as an OSC 777, on a line of its own", () => {
    expect(stepLine("sudo apt update")).toBe(`sudo apt update\nprintf '\\033]777;regulus-done;%s\\007' "$?"\r`);
    expect(stepLine("ls").split("\r")).toHaveLength(2);
  });

  it("types the steps as written, all at once, when the report is off", () => {
    const chain = cmd({ steps: [{ command: "one" }, { command: "two" }], report_result: false });
    expect(plainLines(chain)).toBe("one\rtwo\r");
  });

  it("keeps the report out of a trailing comment or background job", () => {
    // A `;` after either of these would be part of the comment or a syntax
    // error, and the report would never be typed: the newline ends both.
    for (const command of ["echo ok # done", "sleep 1 &"]) {
      const line = stepLine(command);
      expect(line.startsWith(`${command}\nprintf `)).toBe(true);
      expect(line).not.toContain("; printf");
    }
  });

  it("reads the status from the sequence, and ignores any other 777 notification", () => {
    expect(parseDone("regulus-done;0")).toBe(0);
    expect(parseDone("regulus-done;127")).toBe(127);
    expect(parseDone("regulus-done;")).toBeNull();
    expect(parseDone("regulus-done;1;2")).toBeNull();
    expect(parseDone("notify;Build;done")).toBeNull();
  });
});

describe("validateQuickCommands", () => {
  it("accepts a command inside the limits", () => {
    expect(validateQuickCommands([cmd(), cmd({ id: "2", steps: Array.from({ length: 20 }, () => ({ command: "x".repeat(1000) })) })])).toEqual([]);
  });

  it("names the command and the step that break a limit", () => {
    const keys = (c: QuickCommand[]) => validateQuickCommands(c).map((p) => `${p.key}:${p.command}${"step" in p ? `.${p.step}` : ""}`);
    expect(keys([cmd({ name: "  " })])).toEqual(["nodes.terminal.quick.errNameEmpty:0"]);
    expect(keys([cmd({ steps: [] })])).toEqual(["nodes.terminal.quick.errNoSteps:0"]);
    expect(keys([cmd(), cmd({ steps: Array.from({ length: 21 }, () => ({ command: "x" })) })])).toEqual(["nodes.terminal.quick.errTooManySteps:1"]);
    expect(keys([cmd({ steps: [{ command: "ok" }, { command: " " }] })])).toEqual(["nodes.terminal.quick.errStepEmpty:0.1"]);
    expect(keys([cmd({ steps: [{ command: "x".repeat(1001) }] })])).toEqual(["nodes.terminal.quick.errStepLong:0.0"]);
    expect(keys([cmd({ steps: [{ command: "a\nb" }] })])).toEqual(["nodes.terminal.quick.errStepNewline:0.0"]);
  });

  it("allows at most 50 commands", () => {
    const many = Array.from({ length: 51 }, (_, i) => cmd({ id: String(i) }));
    expect(validateQuickCommands(many.slice(0, 50))).toEqual([]);
    expect(validateQuickCommands(many).map((p) => p.key)).toEqual(["nodes.terminal.quick.errTooMany"]);
  });
});
