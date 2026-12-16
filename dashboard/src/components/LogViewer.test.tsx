import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { LogViewer, type LogLine } from ".";

const lines: LogLine[] = [
  { text: "started", time: "10:00:01" },
  { text: "slow query", level: "warn" },
  { text: "crashed", level: "error" },
];
const props = { label: "Log of web", followLabel: "Follow", empty: "No lines yet", levelLabels: { warn: "Warning", error: "Error" } };

describe("LogViewer", () => {
  it("is a log region with the lines in order, the time, and the level in words", () => {
    render(<LogViewer {...props} lines={lines} follow={false} onFollowChange={() => {}} />);
    const log = screen.getByRole("log", { name: "Log of web" });
    expect(log).toHaveAttribute("tabindex", "0");
    expect(log.textContent).toBe("10:00:01startedWarning: slow queryError: crashed");
    expect(screen.getByText("crashed").closest(".log-line")).toHaveClass("error");
    expect(screen.getByText("10:00:01").tagName).toBe("TIME");
  });

  it("says so when there are no lines", () => {
    render(<LogViewer {...props} lines={[]} follow onFollowChange={() => {}} />);
    expect(screen.getByText("No lines yet")).toBeInTheDocument();
  });

  it("the follow switch is named, reflects follow and reports a change from the keyboard", async () => {
    const onChange = vi.fn();
    render(<LogViewer {...props} lines={lines} follow={false} onFollowChange={onChange} />);
    const sw = screen.getByRole("switch", { name: "Follow" });
    expect(sw).not.toBeChecked();
    sw.focus();
    await userEvent.keyboard(" ");
    expect(onChange).toHaveBeenCalledWith(true);
  });

  it("while following it scrolls to the end when lines arrive, and scrolling up turns following off", () => {
    const onChange = vi.fn();
    const { rerender } = render(<LogViewer {...props} lines={lines} follow onFollowChange={onChange} />);
    const log = screen.getByRole("log");
    Object.defineProperty(log, "scrollHeight", { configurable: true, value: 500 });
    Object.defineProperty(log, "clientHeight", { configurable: true, value: 100 });
    rerender(<LogViewer {...props} lines={[...lines, { text: "next" }]} follow onFollowChange={onChange} />);
    expect(log.scrollTop).toBe(500);
    // the scroll event of that move is ours, not the person's
    log.dispatchEvent(new Event("scroll"));
    expect(onChange).not.toHaveBeenCalled();
    log.scrollTop = 100;
    log.dispatchEvent(new Event("scroll"));
    expect(onChange).toHaveBeenCalledWith(false);
  });
});
