import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { BulkBar, Button, Card, EmptyState, FactList, Field, Input, Notice, PageHeader, ProgressBar, SelectBox, SettingRow, StatusBadge, Switch } from ".";

describe("Button", () => {
  it("is type=button unless it says it submits, and a variant is a class", () => {
    render(
      <>
        <Button>plain</Button>
        <Button variant="primary" type="submit">go</Button>
        <Button variant="danger-solid">del</Button>
      </>,
    );
    expect(screen.getByText("plain")).toHaveAttribute("type", "button");
    expect(screen.getByText("go")).toHaveAttribute("type", "submit");
    expect(screen.getByText("go")).toHaveClass("primary");
    expect(screen.getByText("del")).toHaveClass("danger", "solid");
  });
  it("busy disables and says so", () => {
    render(<Button busy>wait</Button>);
    expect(screen.getByText("wait")).toBeDisabled();
    expect(screen.getByText("wait")).toHaveAttribute("aria-busy", "true");
  });
});

describe("Card", () => {
  it("is labelled by its heading", () => {
    render(<Card as="section" headingId="h" title="Password" variant="ruled">body</Card>);
    expect(screen.getByRole("region", { name: "Password" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 3, name: "Password" })).toBeInTheDocument();
  });
  it("plain shows the description", () => {
    render(<Card title="Theme" description="Pick one">x</Card>);
    expect(screen.getByText("Pick one")).toHaveClass("settings-card-desc");
  });
});

describe("Notice", () => {
  it("an error is an alert, the rest are status", () => {
    render(
      <>
        <Notice kind="error">bad</Notice>
        <Notice kind="success">fine</Notice>
        <Notice kind="warn" box>careful</Notice>
      </>,
    );
    expect(screen.getByRole("alert")).toHaveTextContent("bad");
    expect(screen.getAllByRole("status")).toHaveLength(2);
    expect(screen.getByText("careful")).toHaveClass("notice", "warn");
  });
});

describe("the rest", () => {
  it("renders", () => {
    render(
      <>
        <PageHeader title="Settings" id="s" subtitle="sub" />
        <Field label="Name" hint="hint"><Input /></Field>
        <SettingRow id="sw" label="Plugins" hint="on or off"><Switch id="sw" checked onChange={() => {}} /></SettingRow>
        <StatusBadge state="ok">Online</StatusBadge>
        <FactList items={[{ name: "listen", value: "address" }]} mono prose />
        <EmptyState>Nothing</EmptyState>
      </>,
    );
    expect(screen.getByRole("heading", { name: "Settings" })).toBeInTheDocument();
    expect(screen.getByLabelText("Name")).toBeInTheDocument();
    expect(screen.getByRole("switch", { name: "Plugins" })).toBeChecked();
    expect(screen.getByText("Online")).toHaveClass("status", "ok");
    expect(screen.getByText("listen")).toHaveClass("mono");
    expect(screen.getByText("Nothing")).toBeInTheDocument();
  });
});

describe("SelectBox and BulkBar", () => {
  it("a select-all box is mixed when some rows are ticked, and the actions show only with a selection", async () => {
    const onToggle = vi.fn();
    const { rerender } = render(
      <BulkBar label="Actions" selectAll="Select all" allChecked={false} someChecked={false} onToggleAll={onToggle} count={0} countText="0 selected" clearText="Clear" onClear={vi.fn()}>
        <button type="button">Go</button>
      </BulkBar>,
    );
    expect(screen.queryByRole("toolbar")).toBeNull();
    await userEvent.click(screen.getByRole("checkbox", { name: "Select all" }));
    expect(onToggle).toHaveBeenCalled();
    rerender(
      <BulkBar label="Actions" selectAll="Select all" allChecked={false} someChecked onToggleAll={onToggle} count={2} countText="2 selected" clearText="Clear" onClear={vi.fn()}>
        <button type="button">Go</button>
      </BulkBar>,
    );
    expect((screen.getByRole("checkbox", { name: "Select all" }) as HTMLInputElement).indeterminate).toBe(true);
    expect(screen.getByRole("toolbar", { name: "Actions" })).toHaveTextContent("2 selected");
    expect(screen.getByRole("button", { name: "Go" })).toBeInTheDocument();
  });

  it("SelectBox reports the new state", async () => {
    const onChange = vi.fn();
    render(<SelectBox checked={false} label="Select web1" onChange={onChange} />);
    await userEvent.click(screen.getByRole("checkbox", { name: "Select web1" }));
    expect(onChange).toHaveBeenCalledWith(true);
  });
});

describe("ProgressBar", () => {
  it("shows a percent, or only moves when nobody measured it, and turns red when it failed", () => {
    const { rerender } = render(<ProgressBar label="Progress of web1" text="installing" percent={72} />);
    expect(screen.getByRole("progressbar", { name: "Progress of web1" })).toHaveAttribute("aria-valuenow", "72");
    rerender(<ProgressBar label="Progress of web1" text="working" />);
    expect(screen.getByRole("progressbar")).toHaveClass("indeterminate");
    rerender(<ProgressBar label="Progress of web1" text="failed" percent={100} tone="failed" message="why" />);
    expect(screen.getByRole("progressbar")).toHaveClass("failed");
    expect(screen.getByText("why")).toBeInTheDocument();
  });
});

