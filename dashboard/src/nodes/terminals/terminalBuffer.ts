// Helpers for reading the full xterm.js buffer (including scrollback) for copying (#959).

export interface TerminalBufferLineLike {
  readonly isWrapped: boolean;
  translateToString(trimRight?: boolean): string;
}

export interface TerminalBufferLike {
  readonly length: number;
  getLine(y: number): TerminalBufferLineLike | undefined;
}

// readTerminalBuffer extracts every line from the xterm.js buffer (0..length-1),
// joining soft-wrapped lines and trimming trailing whitespace and trailing empty lines.
export function readTerminalBuffer(buffer: TerminalBufferLike): string {
  const lines: string[] = [];
  for (let i = 0; i < buffer.length; i++) {
    const line = buffer.getLine(i);
    if (!line) continue;
    if (line.isWrapped && lines.length > 0) {
      lines[lines.length - 1] += line.translateToString(false);
    } else {
      lines.push(line.translateToString(false));
    }
  }
  const trimmed = lines.map((l) => l.replace(/\s+$/, ""));
  while (trimmed.length > 0 && trimmed[trimmed.length - 1] === "") {
    trimmed.pop();
  }
  return trimmed.join("\n");
}
