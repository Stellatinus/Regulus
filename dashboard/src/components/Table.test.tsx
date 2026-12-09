import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Table } from ".";

type Row = { id: string; name: string; ip: string };
const rows: Row[] = [
  { id: "a", name: "alpha", ip: "10.0.0.1" },
  { id: "b", name: "beta", ip: "10.0.0.2" },
];
const columns = [
  { key: "name", header: "Name", render: (r: Row) => r.name },
  { key: "ip", header: "From", className: "mono", render: (r: Row) => r.ip },
  { key: "act", header: "Actions", hideHeader: true, render: () => <button>go</button> },
];

describe("Table", () => {
  it("writes the cards class and the data-label of each cell from the column header", () => {
    render(<Table rows={rows} rowKey={(r) => r.id} columns={columns} />);
    expect(screen.getByRole("table")).toHaveClass("cards");
    const cells = within(screen.getAllByRole("row")[1]!).getAllByRole("cell");
    expect(cells[0]).toHaveAttribute("data-label", "Name");
    expect(cells[1]).toHaveAttribute("data-label", "From");
    expect(cells[1]).toHaveClass("mono");
    expect(cells[2]).not.toHaveAttribute("data-label");
    expect(screen.getAllByRole("row")).toHaveLength(3);
  });
  it("keeps the header of a hidden column for screen readers", () => {
    render(<Table rows={rows} rowKey={(r) => r.id} columns={columns} />);
    expect(screen.getByRole("columnheader", { name: "Actions" })).toBeInTheDocument();
    expect(screen.getByText("Actions")).toHaveClass("visually-hidden");
  });
  it("shows the empty state instead of the table, and cards={false} stays a plain table", () => {
    const { rerender } = render(<Table rows={[]} rowKey={(r: Row) => r.id} columns={columns} empty="Nothing here" />);
    expect(screen.queryByRole("table")).toBeNull();
    expect(screen.getByText("Nothing here")).toBeInTheDocument();
    rerender(<Table rows={rows} rowKey={(r) => r.id} columns={columns} cards={false} />);
    expect(screen.getByRole("table")).not.toHaveClass("cards");
  });
});
