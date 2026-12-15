import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Button, Card, Notice, Row, Stack, Text } from "./index";

// The primitives that replaced the inline styles and one-off markup (#853).
describe("layout and text helpers", () => {
  it("Row and Stack carry gap, alignment and margins as classes, never a style", () => {
    render(
      <>
        <Row gap={12} justify="between" wrap mb={8} data-testid="row">x</Row>
        <Stack gap={4} shrink data-testid="stack">y</Stack>
        <Text tone="muted" size="sm" mono flush data-testid="text">z</Text>
      </>,
    );
    expect(screen.getByTestId("row")).toHaveClass("row", "gap-12", "justify-between", "wrap-row", "mb-8");
    expect(screen.getByTestId("stack")).toHaveClass("stack", "gap-4", "min-0");
    expect(screen.getByTestId("text")).toHaveClass("text-muted", "text-sm", "mono", "m-0");
    for (const id of ["row", "stack", "text"]) expect(screen.getByTestId(id)).not.toHaveAttribute("style");
  });

  it("Notice note keeps the role of its kind and can override it", () => {
    render(
      <>
        <Notice kind="warn" note>a</Notice>
        <Notice kind="warn" note role="alert">b</Notice>
        <Notice kind="info" note role="none">c</Notice>
        <Notice kind="error" callout as="div">d</Notice>
      </>,
    );
    expect(screen.getByText("a")).toHaveAttribute("role", "status");
    expect(screen.getByText("a")).toHaveClass("note", "warn");
    expect(screen.getByText("b")).toHaveAttribute("role", "alert");
    expect(screen.getByText("c")).not.toHaveAttribute("role");
    expect(screen.getByText("d")).toHaveAttribute("role", "alert");
    expect(screen.getByText("d")).toHaveClass("callout");
  });

  it("Card panel has its heading, actions and accessible name; Button bare is a plain button", () => {
    render(
      <Card variant="panel" as="section" title="Roles" headingId="h" actions={<Button variant="bare">add</Button>}>
        body
      </Card>,
    );
    expect(screen.getByRole("region", { name: "Roles" })).toHaveClass("panel");
    expect(screen.getByRole("heading", { name: "Roles" }).parentElement).toHaveClass("panel-head");
    expect(screen.getByRole("button", { name: "add" })).toHaveClass("bare-btn");
  });
});
