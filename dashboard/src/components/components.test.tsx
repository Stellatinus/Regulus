import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { BulkBar, Button, Card, EditorPanel, EditorShell, EmptyState, FactList, Field, FlowArrow, FlowCanvas, FlowCard, FlowChip, FlowNode, FlowStrip, Input, Notice, PageHeader, ProgressBar, SelectBox, SettingRow, StatusBadge, StepCard, Switch } from ".";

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


describe("the automation designer pieces (V4 Automazioni)", () => {
  it("FlowCard is one article with a name, a badge, a meta line, a strip and actions; paused dims it", () => {
    render(
      <FlowCard title="Nightly" label="Nightly" badge={<StatusBadge variant="soft">Draft</StatusBadge>} meta="Last run: none" actions={<Button variant="action">Edit</Button>} paused>
        <FlowStrip>
          <FlowChip variant="trigger">go</FlowChip>
          <FlowArrow />
          <FlowChip variant="action">act</FlowChip>
          <FlowChip variant="requires">needs</FlowChip>
          <FlowChip>plain</FlowChip>
        </FlowStrip>
      </FlowCard>,
    );
    const card = screen.getByRole("article", { name: "Nightly" });
    expect(card).toHaveClass("auto-card", "paused");
    expect(screen.getByText("Draft")).toHaveClass("badge", "soft");
    expect(screen.getByText("Last run: none")).toHaveClass("mono");
    expect(screen.getByText("go")).toHaveClass("flow-chip", "trigger");
    expect(screen.getByText("act")).toHaveClass("flow-chip", "action");
    expect(screen.getByText("needs")).toHaveClass("flow-chip", "requires");
    expect(screen.getByText("plain")).toHaveClass("flow-chip");
    // the arrow is only a drawing
    expect(screen.getByText("→")).toHaveAttribute("aria-hidden", "true");
    expect(screen.getByRole("button", { name: "Edit" })).toHaveClass("action-btn");
  });

  it("FlowCanvas holds nodes of three variants, and a joined node has a connector above it", () => {
    const { container } = render(
      <FlowCanvas label="Flow">
        <FlowNode variant="trigger" kind="Trigger" title="Alert opens" detail="Target: ALL" mono />
        <FlowNode joined variant="requires" kind="Needs" title="app indexer" />
        <FlowNode joined variant="action" kind="Action" title="Send" detail="text" />
      </FlowCanvas>,
    );
    expect(screen.getByRole("group", { name: "Flow" })).toHaveClass("flow-preview-canvas");
    expect(container.querySelectorAll(".flow-node-box.trigger, .flow-node-box.requires, .flow-node-box.action")).toHaveLength(3);
    expect(container.querySelectorAll(".flow-connector")).toHaveLength(2);
    expect(container.querySelector(".flow-connector")).toHaveAttribute("aria-hidden", "true");
    expect(screen.getByText("Target: ALL")).toHaveClass("mono");
  });

  it("EditorShell is a form with an id when it has onSubmit; a StepCard has a numbered label and a remove button", async () => {
    const onSubmit = vi.fn((e: { preventDefault: () => void }) => e.preventDefault());
    const onRemove = vi.fn();
    const { container } = render(
      <EditorShell id="f" onSubmit={onSubmit}>
        <EditorPanel>
          <StepCard label="STEP #1" remove={<Button variant="action-danger" onClick={onRemove}>Remove</Button>}>
            <Input aria-label="detail" />
          </StepCard>
          <Button type="submit">go</Button>
        </EditorPanel>
      </EditorShell>,
    );
    expect(container.querySelector("form#f")).toHaveClass("editor-shell");
    expect(screen.getByRole("group", { name: "STEP #1" })).toHaveClass("editor-step-card");
    expect(screen.getByRole("button", { name: "Remove" })).toHaveClass("action-btn", "rose");
    await userEvent.click(screen.getByRole("button", { name: "Remove" }));
    expect(onRemove).toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "go" }));
    expect(onSubmit).toHaveBeenCalled();
  });

  it("Switch tone ok is the green switch of a list row; PageHeader look v4 and EmptyState title are variants, not new components", () => {
    render(
      <>
        <Switch id="s" tone="ok" label="on" checked onChange={() => undefined} />
        <PageHeader look="v4" title="Automations" subtitle="line" />
        <EmptyState title="Nothing yet">Make one</EmptyState>
      </>,
    );
    expect(screen.getByRole("switch", { name: "on" })).toHaveClass("switch", "tone-ok");
    expect(screen.getByRole("heading", { name: "Automations" }).closest(".section-header")).toHaveClass("v4");
    expect(screen.getByText("Nothing yet")).toHaveClass("empty-title");
    expect(screen.getByText("Make one")).toHaveClass("empty-sub");
  });
});
