import { describe, expect, it } from "vitest";
import { readTerminalBuffer, type TerminalBufferLike } from "./terminalBuffer";

function fakeBuffer(rows: { text: string; wrapped?: boolean }[]): TerminalBufferLike {
  return {
    length: rows.length,
    getLine: (y) => {
      const r = rows[y];
      if (!r) return undefined;
      return {
        isWrapped: Boolean(r.wrapped),
        translateToString: (trimRight?: boolean) => (trimRight ? r.text.replace(/\s+$/, "") : r.text),
      };
    },
  };
}

describe("readTerminalBuffer", () => {
  it("extracts scrollback and visible lines while trimming trailing empty lines", () => {
    const buf = fakeBuffer([
      { text: "scrollback-1    " },
      { text: "scrollback-2" },
      { text: "visible-1   " },
      { text: "   " },
      { text: "" },
    ]);
    expect(readTerminalBuffer(buf)).toBe("scrollback-1\nscrollback-2\nvisible-1");
  });

  it("joins soft-wrapped lines without inserting newlines or dropping spaces at wrap boundary", () => {
    const buf = fakeBuffer([
      { text: "echo hello " },
      { text: "world     ", wrapped: true },
      { text: "next line" },
    ]);
    expect(readTerminalBuffer(buf)).toBe("echo hello world\nnext line");
  });

  it("returns an empty string for an empty buffer", () => {
    expect(readTerminalBuffer(fakeBuffer([{ text: "   " }, { text: "" }]))).toBe("");
  });
});
