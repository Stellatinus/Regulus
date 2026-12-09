import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Button, Card, EmptyState, FactList, Field, Input, Notice, PageHeader, SettingRow, StatusBadge, Switch } from ".";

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
